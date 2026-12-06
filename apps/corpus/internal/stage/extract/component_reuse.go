package extract

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
)

type componentResolved struct {
	selected selection
	nodes    []vbpl.Node
	ocrData  []byte
	members  map[string]string
}

func (s *Stage) verifyComponentReuse(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var resolved componentResolved
	request, authority, err := s.prepareComponentAdmissionResolved(ctx, env, run, item, art, &resolved)
	if err != nil {
		return err
	}
	if request.Selection != nil && request.Selection.Source != "none" {
		listed, _, bodyBytes, readErr := artifact.ReadVerifiedMemberBounded(ctx, request.Dir, "body.json", request.ManifestSHA256, -1, fetch.ComponentMemberLimit)
		if readErr != nil {
			return fmt.Errorf("read verified component body: %w", readErr)
		}
		if !listed {
			return fmt.Errorf("component body is not a manifest member")
		}
		var body struct {
			TextSource string `json:"text_source"`
		}
		if err = json.Unmarshal(bodyBytes, &body); err != nil {
			return fmt.Errorf("decode component body: %w", err)
		}
		if body.TextSource == "none" {
			materialized, materializeErr := s.materializeComponentBody(ctx, item.Key, resolved.selected, resolved.nodes, resolved.ocrData, resolved.members)
			if materializeErr != nil {
				return materializeErr
			}
			if materialized.emptyProof == nil {
				return fmt.Errorf("component body falsely claims empty selection")
			}
			request.EmptyProof = materialized.emptyProof
		}
	}
	if err = fetch.VerifyComponentArtifact(ctx, request); err != nil {
		return err
	}
	return checkComponentCurrent(ctx, env, run, item, authority)
}

func (s *Stage) prepareComponentAdmissionResolved(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result, resolved *componentResolved) (fetch.ComponentAdmissionRequest, componentItem, error) {
	var request fetch.ComponentAdmissionRequest
	var empty componentItem
	recipe := s.Recipe(run.Snapshot)
	expectedPath := env.Artifacts.Abs(filepath.Join("extract", item.InputHash+"-"+recipe))
	if recipe == "" || recipe != run.Snapshot.Recipes["extract"] || art.InputHash != item.InputHash || filepath.Clean(env.Artifacts.Abs(art.Path)) != filepath.Clean(expectedPath) {
		return request, empty, fmt.Errorf("component artifact authority mismatch")
	}
	authority, err := captureComponentAuthority(ctx, env, run, item)
	if err != nil {
		return request, empty, err
	}
	request = fetch.ComponentAdmissionRequest{Dir: env.Artifacts.Abs(art.Path), ManifestSHA256: art.SHA256, Key: item.Key, Snapshot: run.Snapshot, ItemRecipe: recipe, InputHash: item.InputHash}
	switch authority.Action {
	case "absent":
		request.InventoryAbsent = true
		return request, authority, nil
	case "inactive":
		return fetch.ComponentAdmissionRequest{}, empty, fmt.Errorf("inactive key has committed fetch")
	}
	input := authority.Input
	fetchDir := env.Artifacts.Abs(input.Path)
	members, err := verifiedComponentFetchMembers(ctx, fetchDir, input.Sha256, run.Snapshot.ExtractRecordContract)
	if err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, err
	}
	selected, nodes, ocrData, bodyHash, err := s.resolveComponentSelection(ctx, env, run, item.Key, input, members)
	if err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, err
	}
	if resolved != nil {
		*resolved = componentResolved{selected: selected, nodes: nodes, ocrData: ocrData, members: members}
	}
	detector, err := deriveDetectorInputsV1(selected, ocrData)
	if err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, fmt.Errorf("derive component detector: %w", err)
	}
	document, err := fetch.ReadVerifiedDocument(ctx, fetchDir, item.Key, input.Sha256, run.Snapshot.ExtractRecordContract)
	if err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, fmt.Errorf("read verified fetch document: %w", err)
	}
	inputs, err := bodyInputsForSelection(item.Key, selected, members, s.waivers.find(item.Key))
	if err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, fmt.Errorf("derive body inputs: %w", err)
	}
	canonical, err := canonicalBodyObject(inputs)
	if err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, fmt.Errorf("canonical body inputs: %w", err)
	}
	choice := &fetch.VerifiedComponentSelection{Source: selected.source, InputHash: bodyHash, Detector: detector, BodyInputsSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))}
	if selected.source == "none" {
		choice.Gap = selected.gap
	}
	if selected.source == "ocr" || selected.source == "html_transcription" {
		choice.FileName, choice.FileSHA256 = selected.name, selected.hash
	}
	request.Document, request.FetchSHA256, request.FetchDir, request.Selection = &document, input.Sha256, fetchDir, choice
	if err = checkComponentCurrent(ctx, env, run, item, authority); err != nil {
		return fetch.ComponentAdmissionRequest{}, empty, err
	}
	return request, authority, nil
}

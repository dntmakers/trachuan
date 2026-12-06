package extract

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
)

func (s *Stage) processComponents(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	authority, err := captureComponentAuthority(ctx, env, run, item)
	if err != nil {
		return stage.Output{}, err
	}
	if authority.Action == "inactive" {
		return s.processInactiveComponent(ctx, env, run, item, authority)
	}
	recipe := s.Recipe(run.Snapshot)
	placeholder := artifact.Result{Path: filepath.Join(s.Name(), item.InputHash+"-"+recipe), InputHash: item.InputHash}
	var resolved componentResolved
	request, admissionAuthority, err := s.prepareComponentAdmissionResolved(ctx, env, run, item, placeholder, &resolved)
	if errors.Is(err, vbpl.ErrTreeTooLarge) {
		if checkErr := checkComponentCurrent(ctx, env, run, item, authority); checkErr != nil {
			return stage.Output{}, checkErr
		}
		return stage.Output{State: "gap", Gaps: []stage.Gap{{Kind: "tree_too_large"}}}, nil
	}
	if err != nil {
		return stage.Output{}, err
	}
	authority = admissionAuthority
	var members componentArtifact
	if request.InventoryAbsent {
		if item.InputHash != stage.ComponentAbsentInputHash(item.Key, run.Snapshot.DOCXAppendices.RegistrySHA256) {
			return stage.Output{}, stage.Retryable(fmt.Errorf("component absent input changed"))
		}
		members, err = s.serializeAbsentComponent(run.Snapshot, item.Key)
	} else {
		if request.Selection == nil || item.InputHash != stage.ComponentPresentInputHash(request.Selection.InputHash, run.Snapshot.DOCXAppendices.RegistrySHA256) {
			return stage.Output{}, stage.Retryable(fmt.Errorf("component input changed"))
		}
		members, err = s.renderComponentPresent(ctx, run, item, &request, resolved)
	}
	if err != nil {
		return stage.Output{}, fmt.Errorf("serialize component extract: %w", err)
	}
	art, err := env.Artifacts.PublishValidated(ctx, s.Name(), item.InputHash, recipe, func(dir string) error {
		for _, member := range []struct {
			name string
			data []byte
		}{{"text.json", members.Text}, {"body.json", members.Body}, {"provisions.json", members.Provisions}, {"report.json", members.Report}} {
			if writeErr := os.WriteFile(filepath.Join(dir, member.name), member.data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return ctx.Err()
	}, func(dir, manifestHash string) error {
		if checkErr := checkComponentCurrent(ctx, env, run, item, authority); checkErr != nil {
			return checkErr
		}
		verified := request
		verified.Dir, verified.ManifestSHA256 = dir, manifestHash
		if verifyErr := fetch.VerifyComponentArtifact(ctx, verified); verifyErr != nil {
			return verifyErr
		}
		return checkComponentCurrent(ctx, env, run, item, authority)
	})
	if err != nil {
		return stage.Output{}, fmt.Errorf("publish component extract: %w", err)
	}
	return stage.Output{Artifact: &art, State: "done"}, nil
}

func (s *Stage) renderComponentPresent(ctx context.Context, run stage.Run, item stage.Item, request *fetch.ComponentAdmissionRequest, resolved componentResolved) (componentArtifact, error) {
	materialized, err := s.materializeComponentBody(ctx, item.Key, resolved.selected, resolved.nodes, resolved.ocrData, resolved.members)
	if err != nil {
		return componentArtifact{}, err
	}
	request.EmptyProof = materialized.emptyProof
	result, err := s.serializePresentComponents(ctx, run.Snapshot, materialized.body, materialized.text, request.FetchDir, request.FetchSHA256)
	if err != nil {
		if _, verifyErr := verifiedComponentFetchMembers(ctx, request.FetchDir, request.FetchSHA256, run.Snapshot.ExtractRecordContract); verifyErr != nil {
			return componentArtifact{}, verifyErr
		}
		return componentArtifact{}, err
	}
	return result, nil
}

func componentBodyLocators(record *textRecord) map[string]string {
	locators := make(map[string]string)
	if record == nil {
		return locators
	}
	for _, p := range record.Provisions {
		if record.TextSource == "ocr" {
			locators[p.NodeID] = fmt.Sprintf("line:%d-%d", p.StartLine, p.EndLine)
		} else {
			locators[p.NodeID] = fmt.Sprintf("block:%d-%d", p.StartOrdinal, p.EndOrdinal)
		}
	}
	return locators
}

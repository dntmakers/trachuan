package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releasechanges"
)

type componentAdmissionRequest struct {
	dir, manifestHash, key, snapshot string
	fetchDir                         string
	ctx                              context.Context
	itemRecipe, fetchHash, inputHash string
	document                         *Document
	selection                        *verifiedComponentSelection
	absence                          *verifiedFetchAbsence
	appendixEvidence                 []verifiedAppendixEvidence
	emptyProof                       *ComponentEmptyProof
}

type verifiedAppendixEvidence struct {
	Key, ID, FileSHA256, ParserRecipe, State string
	Complete                                 bool
	Units                                    []verifiedAppendixUnit
}

type verifiedAppendixUnit struct {
	Provision componentBodyProvision
	Locator   string
	Cells     []string
}

type verifiedFetchAbsence struct{ Key string }

type componentAdmissionResult struct {
	body       *componentBody
	members    componentMembers
	diagnostic bool
}

type verifiedComponentSelection struct {
	Source, InputHash, FileName, FileSHA256, Gap, BodyInputsSHA256 string
	Detector                                                       DetectorInputsV1
}

func admitComponent(request componentAdmissionRequest) (*componentAdmissionResult, error) {
	return admitComponentWire(request, func(text map[string]json.RawMessage, gaps json.RawMessage) error {
		return verifyComponentEmptyProof(text, gaps, request.emptyProof)
	})
}

func admitComponentWire(request componentAdmissionRequest, verifyEmpty func(map[string]json.RawMessage, json.RawMessage) error) (*componentAdmissionResult, error) {
	if request.ctx == nil {
		request.ctx = context.Background()
	}
	if err := validateComponentJSON([]byte(request.snapshot), '{'); err != nil {
		return nil, fmt.Errorf("invalid frozen snapshot: %w", err)
	}
	snapshot, err := detectorObjectMode([]byte(request.snapshot), true)
	if err != nil {
		return nil, err
	}
	var contract string
	var recipes map[string]string
	if bodyRequired(snapshot, "extract_record_contract", &contract) != nil || (contract != "docx-appendices/1" && contract != "docx-appendices/2") || bodyRequired(snapshot, "Recipes", &recipes) != nil || !detectorHash(recipes["extract"]) || request.itemRecipe != recipes["extract"] {
		return nil, fmt.Errorf("unbound component declaration")
	}
	decl, err := bodyObject(snapshot["docx_appendices"], "registry_yaml", "registry_sha256", "body_recipe_sha256", "parser_recipe_sha256")
	if err != nil {
		return nil, fmt.Errorf("component declaration: %w", err)
	}
	var registry, registryHash, bodyRecipe, parserRecipe string
	for name, dst := range map[string]*string{"registry_yaml": &registry, "registry_sha256": &registryHash, "body_recipe_sha256": &bodyRecipe, "parser_recipe_sha256": &parserRecipe} {
		if err = bodyRequired(decl, name, dst); err != nil {
			return nil, err
		}
	}
	if !detectorHash(registryHash) || !detectorHash(bodyRecipe) || !detectorHash(parserRecipe) || fmt.Sprintf("%x", sha256.Sum256([]byte(registry))) != registryHash {
		return nil, fmt.Errorf("invalid frozen declaration")
	}
	entries, err := source.ParseDOCXAppendices([]byte(registry))
	if err != nil {
		return nil, fmt.Errorf("invalid frozen registry: %w", err)
	}
	if request.absence != nil {
		return admitAbsentComponent(request, entries, registryHash, bodyRecipe, parserRecipe, contract)
	}
	if request.document == nil || request.document.Key != request.key || !detectorHash(request.fetchHash) {
		return nil, fmt.Errorf("present fetch input required")
	}
	members, err := readComponentMembersContext(request.ctx, request.dir, request.manifestHash)
	if err != nil {
		return nil, err
	}
	if request.selection == nil || !detectorHash(request.selection.InputHash) {
		return nil, fmt.Errorf("verified selection required")
	}
	text, err := componentTextFields(members.text, request.selection.Source, contract == "docx-appendices/2")
	if err != nil {
		return nil, fmt.Errorf("component text: %w", err)
	}
	var aggregateSource string
	if bodyRequired(text, "text_source", &aggregateSource) != nil {
		return nil, fmt.Errorf("invalid aggregate source")
	}
	lineageFields := make(map[string]json.RawMessage, len(text))
	for key, value := range text {
		lineageFields[key] = value
	}
	sourceBytes, err := json.Marshal(request.selection.Source)
	if err != nil {
		return nil, err
	}
	delete(lineageFields, "selected_text_source")
	lineageFields["text_source"] = sourceBytes
	lineageBytes, err := json.Marshal(lineageFields)
	if err != nil {
		return nil, err
	}
	textSource, observed, err := VerifyExtractLineageV1Bytes(lineageBytes, request.fetchHash, request.selection.InputHash)
	if err != nil || textSource != request.selection.Source || !reflect.DeepEqual(observed, request.selection.Detector) {
		return nil, fmt.Errorf("body lineage or verified selection mismatch")
	}
	if err = validateComponentSelection(text, request.document, *request.selection); err != nil {
		return nil, err
	}
	if stage.ComponentPresentInputHash(request.selection.InputHash, registryHash) != request.inputHash {
		return nil, fmt.Errorf("component input mismatch")
	}
	components, err := bodyObject(text["components"], "body", "appendices", "provisions")
	if err != nil {
		return nil, err
	}
	bodyMeta, err := bodyObject(components["body"], "text_source", "text_complete", "recipe_sha256", "extract_sha256", "gap_kinds")
	if err != nil {
		return nil, err
	}
	var bodyDigest, metaRecipe, metaSource string
	var complete, metaComplete bool
	if bodyRequired(text, "text_complete", &complete) != nil || bodyRequired(bodyMeta, "text_complete", &metaComplete) != nil || bodyRequired(bodyMeta, "text_source", &metaSource) != nil || bodyRequired(bodyMeta, "recipe_sha256", &metaRecipe) != nil || bodyRequired(bodyMeta, "extract_sha256", &bodyDigest) != nil {
		return nil, fmt.Errorf("invalid body metadata")
	}
	gapKinds, err := componentStringArray(bodyMeta["gap_kinds"], false, true)
	if err != nil {
		return nil, fmt.Errorf("invalid body gap kinds: %w", err)
	}
	bodyFields, err := detectorObjectMode(members.body, true)
	if err != nil || !detectorHash(request.selection.BodyInputsSHA256) || fmt.Sprintf("%x", sha256.Sum256(bodyFields["inputs"])) != request.selection.BodyInputsSHA256 {
		return nil, fmt.Errorf("body inputs differ from frozen selection")
	}
	body, err := decodeComponentBody(members.body, request.key, bodyRecipe, bodyDigest, request.selection.Source)
	if err != nil {
		return nil, err
	}
	if bodyRecipe != metaRecipe || body.TextSource != metaSource || body.TextComplete != metaComplete {
		return nil, fmt.Errorf("body metadata mismatch")
	}
	if body.TextSource != textSource {
		if contract != "docx-appendices/2" || body.TextSource != "none" || textSource == "none" {
			return nil, fmt.Errorf("body selection mismatch")
		}
		if err = verifyEmpty(text, bodyFields["gaps"]); err != nil {
			return nil, err
		}
	}
	if err = validateSelectedBodyMember(members.body, *request.selection, request, contract == "docx-appendices/2"); err != nil {
		return nil, err
	}
	observed, err = DecodeDetectorInputsV1(text["detector_inputs"], request.selection.Source)
	if err != nil || !reflect.DeepEqual(observed, body.DetectorInputs) {
		return nil, fmt.Errorf("body detector mismatch")
	}
	if err = verifyPresentAppendices(request, entries, parserRecipe, bodyDigest, aggregateSource, complete, members, components, body, gapKinds); err != nil {
		return nil, err
	}
	return &componentAdmissionResult{body: &body, members: members}, nil
}

func checkBodyMemberConsistency(m componentMembers, metadata json.RawMessage, body componentBody, gapKinds []string) error {
	fields, err := bodyObject(m.body, "version", "key", "recipe_sha256", "inputs", "text_source", "text_complete", "provisions", "locators", "gaps", "detector_inputs")
	if err != nil {
		return err
	}
	for _, pair := range [][2]string{{string(fields["provisions"]), string(m.provisions)}, {string(fields["gaps"]), string(m.report)}} {
		a, errA := releasechanges.CanonicalPayload([]byte(`{"v":` + pair[0] + `}`))
		b, errB := releasechanges.CanonicalPayload([]byte(`{"v":` + pair[1] + `}`))
		if errA != nil || errB != nil || a != b {
			return fmt.Errorf("body member mismatch")
		}
	}
	kindSet := map[string]bool{}
	for _, gap := range body.Gaps {
		kindSet[gap.Kind] = true
	}
	kinds := make([]string, 0, len(kindSet))
	for kind := range kindSet {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	if !reflect.DeepEqual(kinds, gapKinds) {
		return fmt.Errorf("body gap kinds mismatch")
	}
	nodes, err := detectorObjectMode(metadata, true)
	if err != nil || len(nodes) != len(body.Provisions) {
		return fmt.Errorf("body node coverage mismatch")
	}
	for _, provision := range body.Provisions {
		node, nodeErr := bodyObject(nodes[provision.NodeID], "component", "text_source", "locator")
		if nodeErr != nil {
			return nodeErr
		}
		var component, source string
		if bodyRequired(node, "component", &component) != nil || component != "body" || bodyRequired(node, "text_source", &source) != nil || source != body.TextSource {
			return fmt.Errorf("body node metadata mismatch")
		}
		locator, exists := body.Locators[provision.NodeID]
		if exists {
			var actual string
			if bodyRequired(node, "locator", &actual) != nil || actual != locator {
				return fmt.Errorf("body locator mismatch")
			}
		} else if string(node["locator"]) != "null" {
			return fmt.Errorf("unexpected body locator")
		}
	}
	return nil
}

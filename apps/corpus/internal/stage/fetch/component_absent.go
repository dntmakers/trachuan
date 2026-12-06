package fetch

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func admitAbsentComponent(request componentAdmissionRequest, entries []source.DOCXAppendix, registryHash, bodyRecipe, parserRecipe, contract string) (*componentAdmissionResult, error) {
	if request.absence.Key != request.key || request.key == "" || request.document != nil || request.fetchHash != "" || request.selection != nil || len(request.appendixEvidence) != 0 {
		return nil, fmt.Errorf("inconsistent absent fetch assertion")
	}
	if request.inputHash != stage.ComponentAbsentInputHash(request.key, registryHash) {
		return nil, fmt.Errorf("absent input hash mismatch")
	}
	var registrations []source.DOCXAppendix
	for _, entry := range entries {
		if entry.Key == request.key {
			registrations = append(registrations, entry)
		}
	}
	if len(registrations) == 0 {
		return nil, fmt.Errorf("absent key has no registrations")
	}
	members, err := readComponentMembersContext(request.ctx, request.dir, request.manifestHash)
	if err != nil {
		return nil, err
	}
	names := []string{"text_source", "text_complete", "detector_inputs", "components"}
	if contract == "docx-appendices/2" {
		names = append(names, "selected_text_source")
	}
	text, err := bodyObject(members.text, names...)
	if err != nil {
		return nil, err
	}
	if contract == "docx-appendices/2" {
		var selected string
		if bodyRequired(text, "selected_text_source", &selected) != nil || selected != "none" {
			return nil, fmt.Errorf("invalid absent selected source")
		}
	}
	var sourceName string
	var complete bool
	if bodyRequired(text, "text_source", &sourceName) != nil || sourceName != "none" || bodyRequired(text, "text_complete", &complete) != nil || complete {
		return nil, fmt.Errorf("invalid absent aggregate")
	}
	components, err := bodyObject(text["components"], "body", "appendices", "provisions")
	if err != nil {
		return nil, err
	}
	bodyMeta, err := bodyObject(components["body"], "text_source", "text_complete", "recipe_sha256", "extract_sha256", "gap_kinds")
	if err != nil {
		return nil, err
	}
	var recipe, digest, bodySource string
	var bodyComplete bool
	if bodyRequired(bodyMeta, "recipe_sha256", &recipe) != nil || recipe != bodyRecipe || bodyRequired(bodyMeta, "extract_sha256", &digest) != nil || bodyRequired(bodyMeta, "text_source", &bodySource) != nil || bodySource != "none" || bodyRequired(bodyMeta, "text_complete", &bodyComplete) != nil || bodyComplete {
		return nil, fmt.Errorf("invalid absent body metadata")
	}
	gapKinds, err := componentStringArray(bodyMeta["gap_kinds"], false, true)
	if err != nil || len(gapKinds) != 0 {
		return nil, fmt.Errorf("invalid absent body gap kinds")
	}
	body, err := decodeComponentBody(members.body, request.key, bodyRecipe, digest)
	if err != nil {
		return nil, err
	}
	if body.TextSource != "none" || body.TextComplete || len(body.Provisions) != 0 || len(body.Locators) != 0 || len(body.Gaps) != 0 {
		return nil, fmt.Errorf("invalid absent body")
	}
	bodyFields, err := bodyObject(members.body, "version", "key", "recipe_sha256", "inputs", "text_source", "text_complete", "provisions", "locators", "gaps", "detector_inputs")
	if err != nil {
		return nil, err
	}
	inputs, err := bodyObject(bodyFields["inputs"], "members", "candidates", "ocr", "waiver", "mismatch")
	if err != nil || string(inputs["members"]) != "[]" || string(inputs["candidates"]) != "[]" || string(inputs["ocr"]) != "null" || string(inputs["waiver"]) != "null" || string(inputs["mismatch"]) != "null" {
		return nil, fmt.Errorf("invalid absent inputs")
	}
	wantTree := "not_applicable"
	if strings.HasPrefix(request.key, "vn:vbpl:") {
		wantTree = "no_pair"
	}
	want := DetectorInputsV1{Version: 1, OCRCheck: OCRCheckObservation{State: "not_selected"}, TreeTranscription: TreeTranscriptionV1{State: wantTree}}
	observed, err := DecodeDetectorInputsV1(text["detector_inputs"], "none")
	if err != nil || !reflect.DeepEqual(observed, want) || !reflect.DeepEqual(body.DetectorInputs, want) {
		return nil, fmt.Errorf("invalid absent observation")
	}
	var provisions []json.RawMessage
	if json.Unmarshal(members.provisions, &provisions) != nil || provisions == nil || len(provisions) != 0 {
		return nil, fmt.Errorf("invalid absent provisions")
	}
	nodes, err := detectorObjectMode(components["provisions"], true)
	if err != nil || len(nodes) != 0 {
		return nil, fmt.Errorf("invalid absent node metadata")
	}
	if err = validateAbsentAppendices(components["appendices"], members.report, registrations, parserRecipe); err != nil {
		return nil, err
	}
	return &componentAdmissionResult{diagnostic: true, members: members}, nil
}

func validateAbsentAppendices(data, report []byte, registrations []source.DOCXAppendix, parserRecipe string) error {
	var appendices, gaps []json.RawMessage
	if json.Unmarshal(data, &appendices) != nil || appendices == nil || len(appendices) != len(registrations) || json.Unmarshal(report, &gaps) != nil || gaps == nil || len(gaps) != len(registrations) {
		return fmt.Errorf("absent appendix coverage mismatch")
	}
	for i, registration := range registrations {
		fields, err := bodyObject(appendices[i], "id", "file_sha256", "parser_recipe_sha256", "state", "text_complete", "unit_count")
		if err != nil {
			return err
		}
		var id, fileHash, parser, state string
		var complete bool
		var count int
		if bodyRequired(fields, "id", &id) != nil || id != registration.ID || bodyRequired(fields, "file_sha256", &fileHash) != nil || fileHash != registration.FileSHA256 || bodyRequired(fields, "parser_recipe_sha256", &parser) != nil || parser != parserRecipe || bodyRequired(fields, "state", &state) != nil || state != "stale" || bodyRequired(fields, "text_complete", &complete) != nil || complete || bodyRequired(fields, "unit_count", &count) != nil || count != 0 {
			return fmt.Errorf("invalid absent appendix")
		}
		gap, err := bodyObject(gaps[i], "Kind", "Detail", "Source", "Origin", "Cause", "Endpoint", "HTTPStatus", "EvidenceRef")
		if err != nil {
			return err
		}
		var g stage.Gap
		for name, dst := range map[string]any{"Kind": &g.Kind, "Detail": &g.Detail, "Source": &g.Source, "Origin": &g.Origin, "Cause": &g.Cause, "Endpoint": &g.Endpoint, "EvidenceRef": &g.EvidenceRef} {
			if err = bodyRequired(gap, name, dst); err != nil {
				return err
			}
		}
		if string(gap["HTTPStatus"]) != "null" {
			if err = bodyRequired(gap, "HTTPStatus", &g.HTTPStatus); err != nil {
				return err
			}
		}
		parts := strings.SplitN(g.Detail, ":", 3)
		if g.Kind != "appendix_registration_stale" || len(parts) != 3 || parts[0] != "appendix" || parts[1] != registration.ID {
			return fmt.Errorf("invalid absent stale report")
		}
		if err = g.Validate(); err != nil {
			return err
		}
	}
	return nil
}

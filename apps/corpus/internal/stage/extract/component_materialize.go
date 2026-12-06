package extract

import (
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
)

type componentMaterialization struct {
	body       bodyExtract
	text       []byte
	emptyProof *fetch.ComponentEmptyProof
}

func marshalComponentSelectedText(record *textRecord, selected selection, detector detectorInputsV1) ([]byte, error) {
	if record == nil && selected.source != "source_tree" {
		return nil, fmt.Errorf("missing extract text record")
	}
	if record != nil && record.TextSource != selected.source {
		return nil, fmt.Errorf("extract text source mismatch")
	}
	if record == nil {
		return boundedComponentJSON(struct {
			TextSource string           `json:"text_source"`
			Detector   detectorInputsV1 `json:"detector_inputs"`
		}{TextSource: "source_tree", Detector: detector}, fetch.ComponentMemberLimit, false)
	}
	return boundedComponentJSON(struct {
		*textRecord
		Detector detectorInputsV1 `json:"detector_inputs"`
	}{textRecord: record, Detector: detector}, fetch.ComponentMemberLimit, false)
}

func (s *Stage) materializeComponentBody(ctx context.Context, key string, selected selection, nodes []vbpl.Node, ocrData []byte, verified map[string]string) (componentMaterialization, error) {
	var result componentMaterialization
	detector, err := deriveDetectorInputsV1(selected, ocrData)
	if err != nil {
		return result, fmt.Errorf("derive detector inputs: %w", err)
	}
	rows, gaps, record, err := s.renderSelection(ctx, key, selected, nodes, ocrData, true)
	if err != nil {
		return result, err
	}
	if len(rows) == 0 && selected.source == "source_tree" {
		return result, fmt.Errorf("selected tree emitted no body nodes")
	}
	inputs, err := bodyInputsForSelection(key, selected, verified, s.waivers.find(key))
	if err != nil {
		return result, fmt.Errorf("derive body inputs: %w", err)
	}
	text, err := marshalComponentSelectedText(record, selected, detector)
	if err != nil {
		return result, fmt.Errorf("encode selected text: %w", err)
	}
	emitted := selected.source
	if len(rows) == 0 {
		emitted = "none"
	}
	result.body = bodyExtract{Version: 1, Key: key, RecipeSHA256: s.BodyRecipeHashV2(), Inputs: inputs, TextSource: emitted, TextComplete: stage.BodyTextComplete(len(rows), gaps), Provisions: rows, Locators: componentBodyLocators(record), Gaps: gaps, DetectorInputs: detector}
	result.text = text
	if emitted == "none" && selected.source != "none" {
		var payload map[string]json.RawMessage
		if err = json.Unmarshal(text, &payload); err != nil {
			return componentMaterialization{}, err
		}
		delete(payload, "text_source")
		delete(payload, "detector_inputs")
		proofPayload, encodeErr := boundedComponentJSON(payload, fetch.ComponentMemberLimit, false)
		if encodeErr != nil {
			return componentMaterialization{}, encodeErr
		}
		proofGaps, encodeErr := boundedComponentJSON(gaps, fetch.ComponentMemberLimit, false)
		if encodeErr != nil {
			return componentMaterialization{}, encodeErr
		}
		result.emptyProof = &fetch.ComponentEmptyProof{GapsJSON: proofGaps, PayloadJSON: proofPayload}
	}
	return result, nil
}

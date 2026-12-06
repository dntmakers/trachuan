package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

type committedComponentEvidence struct {
	dir, manifestHash, key, snapshot, itemRecipe, fetchHash, inputHash, fetchDir string
	ctx                                                                          context.Context
	document                                                                     *Document
	absence                                                                      *verifiedFetchAbsence
	appendixEvidence                                                             []verifiedAppendixEvidence
}

func admitCommittedComponent(e committedComponentEvidence) (*componentAdmissionResult, error) {
	if e.ctx == nil {
		e.ctx = context.Background()
	}
	r := componentAdmissionRequest{dir: e.dir, manifestHash: e.manifestHash, key: e.key, snapshot: e.snapshot, itemRecipe: e.itemRecipe, fetchHash: e.fetchHash, inputHash: e.inputHash, fetchDir: e.fetchDir, ctx: e.ctx, document: e.document, absence: e.absence, appendixEvidence: e.appendixEvidence}
	if e.absence == nil {
		members, err := readComponentMembersContext(e.ctx, e.dir, e.manifestHash)
		if err != nil {
			return nil, err
		}
		snapshot, err := detectorObjectMode([]byte(e.snapshot), true)
		if err != nil {
			return nil, err
		}
		var contract string
		if err = bodyRequired(snapshot, "extract_record_contract", &contract); err != nil {
			return nil, err
		}
		text, err := detectorObjectMode(members.text, true)
		if err != nil {
			return nil, err
		}
		var selected string
		if contract == "docx-appendices/2" {
			if err = bodyRequired(text, "selected_text_source", &selected); err != nil {
				return nil, err
			}
		} else {
			components, componentErr := bodyObject(text["components"], "body", "appendices", "provisions")
			if componentErr != nil {
				return nil, componentErr
			}
			body, bodyErr := bodyObject(components["body"], "text_source", "text_complete", "recipe_sha256", "extract_sha256", "gap_kinds")
			if bodyErr != nil {
				return nil, bodyErr
			}
			if err = bodyRequired(body, "text_source", &selected); err != nil {
				return nil, err
			}
		}
		detector, err := DecodeDetectorInputsV1(text["detector_inputs"], selected)
		if err != nil {
			return nil, err
		}
		s := &verifiedComponentSelection{Source: selected, Detector: detector}
		s.InputHash = ExtractInputHash(e.fetchHash, selected)
		switch selected {
		case "none":
			if err = bodyRequired(text, "gap", &s.Gap); err != nil {
				return nil, err
			}
			s.InputHash = ExtractInputHash(e.fetchHash, selected, s.Gap)
		case "ocr":
			check := detector.OCRCheck.OCRCheckDetails
			if check == nil {
				return nil, fmt.Errorf("missing committed OCR check")
			}
			s.InputHash = ExtractInputHash(e.fetchHash, selected, check.TextSHA256, check.ResultSHA256)
		case "source_tree", "html_transcription":
		default:
			return nil, fmt.Errorf("invalid committed selection")
		}
		if selected == "ocr" || selected == "html_transcription" {
			if bodyRequired(text, "file_name", &s.FileName) != nil || bodyRequired(text, "sha256", &s.FileSHA256) != nil {
				return nil, fmt.Errorf("invalid committed selected file")
			}
		}
		if detector.OCRCheck.State == "checked" {
			check := detector.OCRCheck.OCRCheckDetails
			if check == nil {
				return nil, fmt.Errorf("missing committed check")
			}
			s.InputHash = ExtractObservationInputHash(s.InputHash, check.PDFSHA256, check.EngineID, check.TextSHA256, check.CheckerID, check.ResultSHA256)
		}
		body, err := detectorObjectMode(members.body, true)
		if err != nil {
			return nil, err
		}
		s.BodyInputsSHA256 = fmt.Sprintf("%x", sha256.Sum256(body["inputs"]))
		r.selection = s
	}
	return admitComponentWire(r, func(map[string]json.RawMessage, json.RawMessage) error { return nil })
}

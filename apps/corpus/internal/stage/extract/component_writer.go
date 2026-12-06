package extract

import (
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

type componentArtifact struct {
	Text, Body, Provisions, Report []byte
}

type componentBodyMetadata struct {
	TextSource    string   `json:"text_source"`
	TextComplete  bool     `json:"text_complete"`
	RecipeSHA256  string   `json:"recipe_sha256"`
	ExtractSHA256 string   `json:"extract_sha256"`
	GapKinds      []string `json:"gap_kinds"`
}

type componentAppendixMetadata struct {
	ID                 string `json:"id"`
	FileSHA256         string `json:"file_sha256"`
	ParserRecipeSHA256 string `json:"parser_recipe_sha256"`
	State              string `json:"state"`
	TextComplete       bool   `json:"text_complete"`
	UnitCount          int    `json:"unit_count"`
}

type componentNodeMetadata struct {
	Component  string   `json:"component"`
	TextSource string   `json:"text_source"`
	Locator    *string  `json:"locator"`
	Cells      []string `json:"cells,omitempty"`
}

func (s *Stage) componentRegistrations(snapshot stage.Snapshot) ([]source.DOCXAppendix, error) {
	contract, err := stage.ExtractContract(snapshot, snapshot.Recipes["extract"])
	if err != nil || (contract != stage.ExtractRecordComponents && contract != stage.ExtractRecordComponentsV2) || s.Recipe(snapshot) != snapshot.Recipes["extract"] || snapshot.DOCXAppendices.ParserRecipeSHA256 != docx.ParserRecipeSHA256 {
		return nil, fmt.Errorf("invalid component snapshot")
	}
	return source.ParseDOCXAppendices([]byte(snapshot.DOCXAppendices.RegistryYAML))
}

func (s *Stage) serializeComponentBody(snapshot stage.Snapshot, body bodyExtract, bodyText []byte) (componentArtifact, error) {
	return s.serializeComponentBodyLimited(snapshot, body, bodyText, fetch.ComponentMemberLimit)
}

func (s *Stage) serializeComponentBodyLimited(snapshot stage.Snapshot, body bodyExtract, bodyText []byte, limit int64) (componentArtifact, error) {
	registrations, err := s.componentRegistrations(snapshot)
	if err != nil {
		return componentArtifact{}, err
	}
	for _, registration := range registrations {
		if registration.Key == body.Key {
			return componentArtifact{}, fmt.Errorf("registered appendices require composition")
		}
	}
	return serializeComponentBase(snapshot, body, bodyText, []componentAppendixMetadata{}, []stage.Gap{}, limit)
}

func (s *Stage) serializeAbsentComponent(snapshot stage.Snapshot, key string) (componentArtifact, error) {
	return s.serializeAbsentComponentLimited(snapshot, key, fetch.ComponentMemberLimit)
}

func (s *Stage) serializeAbsentComponentLimited(snapshot stage.Snapshot, key string, limit int64) (componentArtifact, error) {
	registrations, err := s.componentRegistrations(snapshot)
	if err != nil {
		return componentArtifact{}, err
	}
	parts := strings.Split(key, ":")
	if len(parts) != 3 || parts[0] != "vn" || (parts[1] != "vbpl" && parts[1] != "chinhphu") || parts[2] == "" {
		return componentArtifact{}, fmt.Errorf("invalid absent key")
	}
	treeState := "not_applicable"
	if parts[1] == "vbpl" {
		treeState = "no_pair"
	}
	detector := detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: treeState}}
	body := bodyExtract{Version: 1, Key: key, RecipeSHA256: snapshot.DOCXAppendices.BodyRecipeSHA256, Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detector}
	metadata := []componentAppendixMetadata{}
	gaps := []stage.Gap{}
	metadataBudget, reportBudget := componentMemberBudget{limit: limit}, componentMemberBudget{limit: limit}
	if err = metadataBudget.reserve(2); err != nil {
		return componentArtifact{}, err
	}
	if err = reportBudget.reserve(2); err != nil {
		return componentArtifact{}, err
	}
	for _, registration := range registrations {
		if registration.Key != key {
			continue
		}
		meta := componentAppendixMetadata{ID: registration.ID, FileSHA256: registration.FileSHA256, ParserRecipeSHA256: snapshot.DOCXAppendices.ParserRecipeSHA256, State: "stale"}
		gap := stage.Gap{Kind: "appendix_registration_stale", Detail: "appendix:" + registration.ID + ":missing fetch input"}
		comma := int64(0)
		if len(metadata) > 0 {
			comma = 1
		}
		if err = metadataBudget.addJSON(meta, comma); err != nil {
			return componentArtifact{}, err
		}
		if err = reportBudget.addJSON(gap, comma); err != nil {
			return componentArtifact{}, err
		}
		metadata = append(metadata, meta)
		gaps = append(gaps, gap)
	}
	if len(metadata) == 0 {
		return componentArtifact{}, fmt.Errorf("absent key is not registered")
	}
	bodyText, err := boundedComponentJSON(struct {
		TextSource string           `json:"text_source"`
		Detector   detectorInputsV1 `json:"detector_inputs"`
	}{TextSource: "none", Detector: detector}, limit, false)
	if err != nil {
		return componentArtifact{}, err
	}
	return serializeComponentBase(snapshot, body, bodyText, metadata, gaps, limit)
}

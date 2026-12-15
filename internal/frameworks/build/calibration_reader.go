package build

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type calibrationPair struct {
	Version  int               `json:"version"`
	Public   CalibrationRecord `json:"public"`
	Entitled CalibrationRecord `json:"entitled"`
}

func readFourCalibration(raw []byte, m buildManifest, caseHash string) (*CalibrationRecord, *CalibrationRecord, error) {
	var pair calibrationPair
	if !isLowerHex64(caseHash) || digest(raw) != m.CalibrationSHA256 || json.Unmarshal(raw, &pair) != nil || pair.Version != 2 || !exactWire(raw, pair) {
		return nil, nil, fmt.Errorf("calibration record mismatch")
	}
	data, err := json.Marshal(m.RetrievalRecipe)
	if err != nil {
		return nil, nil, hide("encode measured recipe", err)
	}
	r, err := steprecipe.DecodeRetrieval(data)
	if err != nil || r.Version != 4 || r.Status != "measured" || !sameRecipe(m.Recipe, expectedFourBuild(r.Families)) || r.Abstention.CalibrationSHA256 != m.CalibrationSHA256 ||
		*r.Abstention.Threshold != pair.Public.Threshold || *r.Abstention.EntitledThreshold != pair.Entitled.Threshold || len(pair.Public.Scores) != len(pair.Entitled.Scores) {
		return nil, nil, fmt.Errorf("build retrieval recipe mismatch")
	}
	draft := m.Recipe.Parameters["retrieval_recipe"]
	draftData, err := json.Marshal(draft)
	if err != nil {
		return nil, nil, hide("encode draft recipe", err)
	}
	d, err := steprecipe.DecodeRetrieval(draftData)
	if err != nil || steprecipe.CalibrationHash(d, denseRecipe(), lexical.Recipe1()) != steprecipe.CalibrationHash(r, denseRecipe(), lexical.Recipe1()) {
		return nil, nil, fmt.Errorf("calibration draft mismatch")
	}
	for i, p := range pair.Public.Scores {
		e := pair.Entitled.Scores[i]
		if p.CaseID != e.CaseID || p.Negative != e.Negative {
			return nil, nil, fmt.Errorf("calibration cases differ")
		}
	}
	if !validRecord(pair.Public, caseHash, steprecipe.CalibrationHash(d, denseRecipe(), lexical.Recipe1())) || !validRecord(pair.Entitled, caseHash, steprecipe.EntitledCalibrationHash(d, denseRecipe(), lexical.Recipe1())) {
		return nil, nil, fmt.Errorf("calibration path mismatch")
	}
	return &pair.Public, &pair.Entitled, nil
}

func validRecord(record CalibrationRecord, caseHash, engineHash string) bool {
	if record.Version != 1 || record.CaseFileSHA256 != caseHash || record.EngineRecipeSHA256 != engineHash || record.QueryEmbedderRecipeSHA256 != embedding.QueryRecipe1().Hash() {
		return false
	}
	seen := map[string]bool{}
	for _, s := range record.Scores {
		if strings.TrimSpace(s.CaseID) == "" || seen[s.CaseID] || s.Cosine != nil && (s.Lookup || *s.Cosine < -1 || *s.Cosine > 1) {
			return false
		}
		seen[s.CaseID] = true
	}
	expected := record
	expected.LookupCount = 0
	return fitCalibration(&expected) == nil && reflect.DeepEqual(expected, record)
}

func validateCalibrationCases(base string, frozen *snapshotParseInputs, record *CalibrationRecord, m buildManifest) error {
	controls, err := readStepRows[Control](frozen, base, "parse", "controls.jsonl")
	if err != nil {
		return err
	}
	cases, _, err := frozen.goldenCases(controls)
	if err != nil {
		return err
	}
	stored, err := readStepRows[GoldenCase](frozen, base, "build", "cases.jsonl")
	if err != nil {
		return err
	}
	if RecipeSHA256(cases) != RecipeSHA256(stored) || !reflect.DeepEqual(m.CaseCounts, CountGoldenCases(cases)) {
		return fmt.Errorf("built case mapping mismatch")
	}
	index := 0
	for _, c := range cases {
		if !calibrationMember(c) {
			continue
		}
		if index >= len(record.Scores) || record.Scores[index].CaseID != c.ID || record.Scores[index].Negative != c.Negative {
			return fmt.Errorf("calibration case mapping mismatch")
		}
		index++
	}
	if index != len(record.Scores) {
		return fmt.Errorf("calibration case mapping mismatch")
	}
	_, binding, err := readFrozenPredecessor(frozen)
	if err != nil {
		return err
	}
	if !equalDownstreamPrevious(m.Downstream.Previous, binding) {
		return fmt.Errorf("build downstream previous mismatch")
	}
	return nil
}

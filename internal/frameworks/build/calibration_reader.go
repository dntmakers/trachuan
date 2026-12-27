package build

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type calibrationPair struct {
	Version  int               `json:"version"`
	Public   CalibrationRecord `json:"public"`
	Entitled CalibrationRecord `json:"entitled"`
}

func readCalibration(raw []byte, m buildManifest, caseHash string) (*CalibrationRecord, *CalibrationRecord, error) {
	mismatch := fmt.Errorf("calibration record mismatch")
	data, err := json.Marshal(m.RetrievalRecipe)
	if err != nil {
		return nil, nil, mismatch
	}
	r, err := steprecipe.DecodeRetrieval(data)
	if err != nil || r.Version != m.Recipe.Version {
		return nil, nil, fmt.Errorf("build retrieval recipe mismatch")
	}
	expected := buildRecipe()
	if r.Version == 4 {
		expected = expectedFourBuild(r.Families)
	}
	if !matchesBuildRecipe(expected, func(r recipe) bool { return sameRecipe(m.Recipe, r) }) {
		return nil, nil, fmt.Errorf("calibration draft mismatch")
	}
	if m.CalibrationSHA256 == "" {
		if caseHash != "" {
			return nil, nil, fmt.Errorf("calibration case file mismatch")
		}
		if len(raw) != 0 || r.Version != 2 || !exactjson.MatchesJSON(data, bootstrapRetrievalRecipe()) {
			return nil, nil, mismatch
		}
		return nil, nil, nil
	}
	if digest(raw) != m.CalibrationSHA256 || r.Status != "measured" || r.Abstention.CalibrationSHA256 != m.CalibrationSHA256 {
		return nil, nil, mismatch
	}
	var pair calibrationPair
	if r.Version == 2 {
		if json.Unmarshal(raw, &pair.Public) != nil || !exactjson.MatchesJSON(raw, pair.Public) {
			return nil, nil, mismatch
		}
	} else if json.Unmarshal(raw, &pair) != nil || pair.Version != 2 || !exactjson.MatchesJSON(raw, pair) {
		return nil, nil, mismatch
	}
	if !isLowerHex64(caseHash) || pair.Public.CaseFileSHA256 != caseHash {
		return nil, nil, fmt.Errorf("calibration case file mismatch")
	}
	draftData, err := json.Marshal(expected.Parameters["retrieval_recipe"])
	if err != nil {
		return nil, nil, mismatch
	}
	draft, err := steprecipe.DecodeRetrieval(draftData)
	if err != nil {
		return nil, nil, mismatch
	}
	publicHash := steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())
	if steprecipe.CalibrationHash(r, denseRecipe(), lexical.Recipe1()) != publicHash || !validRecord(pair.Public, caseHash, publicHash) || *r.Abstention.Threshold != pair.Public.Threshold {
		return nil, nil, mismatch
	}
	if r.Version == 2 {
		return &pair.Public, nil, nil
	}
	if !validRecord(pair.Entitled, caseHash, steprecipe.EntitledCalibrationHash(draft, denseRecipe(), lexical.Recipe1())) || *r.Abstention.EntitledThreshold != pair.Entitled.Threshold || len(pair.Public.Scores) != len(pair.Entitled.Scores) {
		return nil, nil, mismatch
	}
	for i, p := range pair.Public.Scores {
		e := pair.Entitled.Scores[i]
		if p.CaseID != e.CaseID || p.Negative != e.Negative {
			return nil, nil, fmt.Errorf("calibration cases differ")
		}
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
	controls, err := readControls(frozen, base)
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

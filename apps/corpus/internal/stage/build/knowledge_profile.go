package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func knowledgeProfile(snapshot stage.Snapshot, knowledgeHash, reportHash string) (*releasechange.GapProfileBinding, error) {
	if snapshot.GapPolicy == nil {
		return nil, nil
	}
	policy := snapshot.GapPolicy
	if err := policy.Validate(); err != nil || len(policy.Migrations) != 1 {
		return nil, fmt.Errorf("invalid gap policy")
	}
	registry, recipe, err := detector.GapProfilePins(policy.Migrations[0].Mode)
	if err != nil {
		return nil, err
	}
	if snapshot.ExtractRecordContract != stage.ExtractRecordV1 || snapshot.Recipes[stage.EvidenceStage] != recipe {
		return nil, fmt.Errorf("gap profile snapshot mismatch")
	}
	specs, err := detector.CheckedGapProfile(policy.Migrations[0].Mode, registry, recipe)
	if err != nil {
		return nil, err
	}
	if knowledgeHash == "" {
		knowledgeHash = "none"
	}
	if reportHash == "" {
		reportHash = "none"
	}
	return &releasechange.GapProfileBinding{Version: 1, ObservationContract: "knowledge-stale-observation/1", GapPolicy: *policy, EvidenceRecipeSHA256: recipe, DetectorRegistrySHA256: registry, Detectors: specs, KnowledgeSHA256: knowledgeHash, KnowledgeReportSHA256: reportHash}, nil
}

func gapPolicyHash(policy *stage.GapPolicy) string {
	if policy == nil {
		return ""
	}
	migrations := make([]any, 0, len(policy.Migrations))
	for _, m := range policy.Migrations {
		migrations = append(migrations, []any{m.Name, m.Kind, m.Mode})
	}
	data, _ := json.Marshal([]any{policy.RegistrySHA256, migrations})
	return "sha256:" + hashBytes(data)
}

func withGapInput(input string, snapshot stage.Snapshot) string {
	if snapshot.GapPolicy == nil {
		return input
	}
	return stage.RecipeHash("build-gap-input", "1", input, gapPolicyHash(snapshot.GapPolicy), snapshot.Recipes[stage.EvidenceStage])
}

func withGapRecipe(recipe string, snapshot stage.Snapshot) string {
	if snapshot.GapPolicy == nil {
		return recipe
	}
	return stage.RecipeHash("build-gap-observation", "1", recipe, "knowledge-stale-observation/1")
}

func verifyKnowledgeProfileWire(dir string, profile *releasechange.GapProfileBinding, opted bool) error {
	data, err := readKnowledgeBounded(filepath.Join(dir, "build.json"), 16<<20)
	if err != nil {
		return fmt.Errorf("read build record: %w", err)
	}
	return validateKnowledgeProfileWire(data, profile, opted)
}

func validateKnowledgeProfileWire(data []byte, profile *releasechange.GapProfileBinding, opted bool) error {
	var err error
	decoder := json.NewDecoder(bytes.NewReader(data))
	if _, err = decoder.Token(); err != nil {
		return fmt.Errorf("decode build record: %w", err)
	}
	var fields = map[string]json.RawMessage{}
	seenContract := false
	for decoder.More() {
		token, tokenErr := decoder.Token()
		if tokenErr != nil {
			return fmt.Errorf("decode build record key: %w", tokenErr)
		}
		key, ok := token.(string)
		if !ok {
			return fmt.Errorf("invalid build record key")
		}
		var value json.RawMessage
		if err = decoder.Decode(&value); err != nil {
			return fmt.Errorf("decode build record field: %w", err)
		}
		if strings.EqualFold(key, "gap_contract") {
			if seenContract {
				return fmt.Errorf("duplicate gap contract")
			}
			seenContract = true
		}
		fields[key] = value
	}
	if err = stage.ValidateJSONKeySpellings(fields, "gap_contract"); err != nil {
		return err
	}
	raw, present := fields["gap_contract"]
	if !opted {
		if present {
			return fmt.Errorf("unsolicited gap contract")
		}
		return nil
	}
	if !present || profile == nil {
		return fmt.Errorf("missing gap contract")
	}
	expected, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("encode gap contract: %w", err)
	}
	var compact bytes.Buffer
	if err = json.Compact(&compact, raw); err != nil || !bytes.Equal(compact.Bytes(), expected) {
		return fmt.Errorf("invalid gap contract fields")
	}
	return nil
}

func verifyKnowledgeProfile(snapshot stage.Snapshot, actual *releasechange.GapProfileBinding, knowledgeHash, reportHash string) error {
	expected, err := knowledgeProfile(snapshot, knowledgeHash, reportHash)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, expected) {
		return fmt.Errorf("build gap profile mismatch")
	}
	return nil
}

package cli

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func releaseEffectiveGaps(gaps []store.Gap, policy *stage.GapPolicy) (int64, error) {
	if policy == nil || policy.Validate() != nil || len(policy.Migrations) != 1 {
		return 0, fmt.Errorf("invalid release gap policy")
	}
	migration := policy.Migrations[0]
	var effective int64
	for _, gap := range gaps {
		if gap.Kind == migration.Kind && migration.Mode == "enforce" {
			if gap.Stage == stage.EvidenceStage {
				return 0, fmt.Errorf("migrated gap outside inventory")
			}
			if gap.AcceptedAt != nil {
				return 0, fmt.Errorf("enforced migrated gap is accepted")
			}
			continue
		}
		if gap.AcceptedAt == nil {
			effective++
		}
	}
	return effective, nil
}

func verifyReleaseGapInventory(artifacts artifact.Store, items []releaseItem, gaps []store.Gap, key, buildHash string, policy *stage.GapPolicy, recipes map[string]string) (string, error) {
	selected := map[string]releaseItem{}
	for _, item := range items {
		if item.Key != key || item.State != "done" || (item.Stage != "eval" && item.Stage != stage.EvidenceStage) {
			continue
		}
		if recipes[item.Stage] == "" || item.RecipeHash != recipes[item.Stage] {
			return "", fmt.Errorf("release gap artifact recipe differs from snapshot")
		}
		if _, ok := selected[item.Stage]; ok {
			return "", fmt.Errorf("duplicate release gap artifact")
		}
		selected[item.Stage] = item
	}
	evaluation, ok := selected["eval"]
	if !ok {
		return "", fmt.Errorf("missing evaluation gap inventory")
	}
	evidence, ok := selected[stage.EvidenceStage]
	if !ok {
		return "", fmt.Errorf("missing gap findings")
	}
	frozen, err := eval.ReadVerifiedGapInventory(artifacts.Abs(evaluation.Path), evaluation.ArtifactHash)
	if err != nil {
		return "", err
	}
	current, err := eval.EncodeGapInventory(gaps)
	if err != nil || !bytes.Equal(frozen, current) {
		return "", fmt.Errorf("release gaps differ from eval inventory")
	}
	report, err := eval.ReadVerifiedMember(artifacts.Abs(evaluation.Path), evaluation.ArtifactHash, "report.json")
	if err != nil {
		return "", err
	}
	data, err := eval.ReadVerifiedMember(artifacts.Abs(evidence.Path), evidence.ArtifactHash, "findings.json")
	if err != nil {
		return "", err
	}
	file, err := releasechange.DecodeFindings(data)
	if err != nil {
		return "", err
	}
	digest := sha256Hex(frozen)
	_, rel, ok := strings.Cut(key, "/")
	if !ok || file.Schema != 3 || file.Bindings.Rel != rel || !reflect.DeepEqual(file.GapPolicy, policy) || file.Bindings.StageGapsSHA256 != "sha256:"+digest || file.Bindings.ReportSHA256 != "sha256:"+sha256Hex(report) || file.Bindings.BuildArtifactSHA256 != "sha256:"+buildHash || file.Bindings.EvidenceRecipeSHA256 != "sha256:"+evidence.RecipeHash {
		return "", fmt.Errorf("release findings differ from eval inventory or report")
	}
	return digest, nil
}

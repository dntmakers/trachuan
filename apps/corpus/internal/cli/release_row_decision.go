package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

type releaseItem struct {
	Stage, State string
	Key          string `json:"item_key"`
	InputHash    string `json:"input_hash"`
	RecipeHash   string `json:"recipe_hash"`
	ArtifactHash string `json:"artifact_sha256"`
	Path         string `json:"path"`
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func applyReleaseDecision(summary *releaseRun, cc, rel string, snapshot stage.Snapshot, items []releaseItem, artifacts artifact.Store) (bool, error) {
	if err := stage.RequireDecision(cc, rel, snapshot); err != nil {
		return false, err
	}
	evidenceByItem := make(map[int][]string)
	for i, item := range items {
		if item.Stage != stage.EvidenceStage || item.State != "done" {
			continue
		}
		digests, err := evidenceDigests(artifacts.Abs(item.Path), item.ArtifactHash)
		if err != nil {
			return false, err
		}
		evidenceByItem[i] = digests
	}
	decision := snapshot.PreviousReport
	if decision == nil {
		return true, nil
	}
	if !decision.None() && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(decision.SHA256) {
		return false, fmt.Errorf("invalid previous report decision")
	}
	key := cc + "/" + rel
	evidenceDone, reportFound := false, false
	for i, item := range items {
		if item.Key != key || item.State != "done" {
			continue
		}
		switch item.Stage {
		case stage.EvidenceStage:
			digests := evidenceByItem[i]
			summary.FindingsSHA256, summary.IdentitySHA256, summary.ChangesSHA256 = digests[0], digests[1], digests[2]
			evidenceDone = true
		case "eval":
			dir := artifacts.Abs(item.Path)
			manifest, _, data, err := artifact.VerifyFilesCapturedBounded(dir, "report.json", item.ArtifactHash, 256<<20, "report.json")
			if err != nil {
				return false, fmt.Errorf("evaluation artifact failed verification: recorded %s: %w", item.ArtifactHash, err)
			}
			if manifest != item.ArtifactHash {
				return false, fmt.Errorf("evaluation artifact failed verification: manifest %s, recorded %s", manifest, item.ArtifactHash)
			}
			report, err := evaluation.DecodeCurrentReport(data)
			if err != nil {
				return false, fmt.Errorf("evaluation report: %w", err)
			}
			if err = evaluation.ValidateReportSigningPolicy(report); err != nil {
				return false, fmt.Errorf("evaluation report: %w", err)
			}
			summary.EvalReportSHA256 = sha256Hex(data)
			reportFound = true
		}
	}
	if !reportFound {
		return false, fmt.Errorf("release run has no done evaluation")
	}
	if !evidenceDone {
		return false, fmt.Errorf("release run has no done evidence")
	}
	summary.PreviousReportSHA256 = decision.SHA256
	return true, nil
}

var evidenceNames = []string{"findings.json", "identity.jsonl", "changes.jsonl"}

func evidenceDigests(dir, recorded string) ([]string, error) {
	return evidenceDigestsWith(dir, recorded, func(dir, name, hash string, limit int64) (string, map[string]string, []byte, error) {
		return artifact.VerifyFilesCapturedBounded(dir, name, hash, limit, evidenceNames...)
	})
}

func evidenceDigestsWith(dir, recorded string, verify func(string, string, string, int64) (string, map[string]string, []byte, error)) ([]string, error) {
	manifest, digests, data, err := verify(dir, "findings.json", recorded, 16<<20)
	if err != nil {
		return nil, fmt.Errorf("evidence artifact failed verification: %w", err)
	}
	if manifest != recorded {
		return nil, fmt.Errorf("evidence artifact failed verification: manifest %s, recorded %s", manifest, recorded)
	}
	if err = checkReleaseEvidenceFindings(data, digests["findings.json"]); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(evidenceNames))
	for _, name := range evidenceNames {
		out = append(out, digests[name])
	}
	return out, nil
}

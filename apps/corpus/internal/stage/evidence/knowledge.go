package evidence

import (
	"errors"
	"math"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/internal/knowledge"
)

const (
	knowledgeFile = "knowledge.yaml"
	manifestFile  = "MANIFEST.sha256"
)

func readKnowledge(buildDir, manifestSHA256 string) ([]byte, error) {
	listed, _, data, err := artifact.ReadVerifiedMember(buildDir, knowledgeFile, manifestSHA256, math.MaxInt64-1)
	if errors.Is(err, artifact.ErrManifestHashMismatch) {
		return nil, refuse("build artifact failed verification")
	}
	if errors.Is(err, artifact.ErrUnlistedMember) {
		return nil, refuse("build artifact holds a knowledge file its manifest does not list")
	}
	if err != nil {
		return nil, refuse("knowledge file failed verification")
	}
	if !listed {
		return nil, nil
	}
	return data, nil
}

func reviewDecisions(country string, data []byte) ([]ReviewDecision, error) {
	if data == nil {
		return nil, nil
	}
	file, err := knowledge.Parse(country, data)
	if err != nil {
		return nil, &IncompleteError{Reason: "knowledge: " + err.Error()}
	}
	decisions := make([]ReviewDecision, 0, len(file.Decisions))
	for _, d := range file.Decisions {
		decisions = append(decisions, ReviewDecision{ID: d.ID, Key: d.Finding, Fingerprint: d.Fingerprint, Semantics: d.Semantics, FirstRel: d.FirstRel})
	}
	return decisions, nil
}

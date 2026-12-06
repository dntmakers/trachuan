package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/knowledge"
)

type knowledgeReportRecord struct {
	ID          string                       `json:"id"`
	Kind        string                       `json:"kind"`
	TargetKey   string                       `json:"target_key"`
	Outcome     string                       `json:"outcome"`
	Reason      *string                      `json:"reason"`
	Observation *knowledge.FrozenObservation `json:"observation"`
}

type knowledgeReportV2 struct {
	Schema          int                     `json:"schema"`
	Country         string                  `json:"country"`
	Rel             string                  `json:"rel"`
	KnowledgeSHA256 string                  `json:"knowledge_sha256"`
	Records         []knowledgeReportRecord `json:"records"`
	Decisions       [][]any                 `json:"decisions"`
}

func readKnowledgeBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("knowledge artifact exceeds limit")
	}
	return data, nil
}

func knowledgeVerifiedHashes(ctx context.Context, country, rel, dir, manifest string) (string, string, error) {
	presentInput, inputHash, inputData, err := artifact.ReadVerifiedMemberBounded(ctx, dir, knowledgeFileName, manifest, 1<<20, knowledge.MaxFileBytes)
	if err != nil {
		return "", "", fmt.Errorf("verify knowledge member: %w", err)
	}
	presentReport, reportHash, reportData, err := artifact.ReadVerifiedMemberBounded(ctx, dir, knowledgeReportName, manifest, 1<<20, 16<<20)
	if err != nil {
		return "", "", fmt.Errorf("verify knowledge report member: %w", err)
	}
	if presentInput != presentReport {
		return "", "", fmt.Errorf("knowledge file and report must appear together")
	}
	if !presentInput {
		return "", "", nil
	}
	actualHash, err := verifyKnowledgeReportContent(country, rel, inputData, reportData)
	if err != nil {
		return "", "", err
	}
	if actualHash != reportHash {
		return "", "", fmt.Errorf("knowledge report hash mismatch")
	}
	return inputHash, reportHash, nil
}

func knowledgeOptInHashes(country, rel, dir string) (string, string, error) {
	data, err := readKnowledgeBounded(filepath.Join(dir, knowledgeFileName), knowledge.MaxFileBytes)
	if os.IsNotExist(err) {
		if _, reportErr := os.Stat(filepath.Join(dir, knowledgeReportName)); os.IsNotExist(reportErr) {
			return "", "", nil
		} else if reportErr != nil {
			return "", "", reportErr
		}
		return "", "", fmt.Errorf("knowledge file and report must appear together")
	}
	if err != nil {
		return "", "", fmt.Errorf("read knowledge: %w", err)
	}
	reportHash, err := verifyKnowledgeReportBytes(country, rel, dir, data)
	if err != nil {
		return "", "", err
	}
	return hashBytes(data), reportHash, nil
}

func verifyKnowledgeReport(country, rel, dir string) (string, error) {
	inputBytes, err := readKnowledgeBounded(filepath.Join(dir, knowledgeFileName), knowledge.MaxFileBytes)
	if err != nil {
		return "", fmt.Errorf("read knowledge: %w", err)
	}
	return verifyKnowledgeReportBytes(country, rel, dir, inputBytes)
}

func verifyKnowledgeReportBytes(country, rel, dir string, inputBytes []byte) (string, error) {
	data, err := readKnowledgeBounded(filepath.Join(dir, knowledgeReportName), 16<<20)
	if err != nil {
		return "", fmt.Errorf("read knowledge report: %w", err)
	}
	return verifyKnowledgeReportContent(country, rel, inputBytes, data)
}

func verifyKnowledgeReportContent(country, rel string, inputBytes, data []byte) (string, error) {
	inputFile, err := knowledge.ParseOptIn(country, inputBytes)
	if err != nil {
		return "", fmt.Errorf("validate knowledge: %w", err)
	}
	if err = releasechange.PreflightOptInProofJSON(data); err != nil {
		return "", err
	}
	var decoded knowledgeReportV2
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err = decoder.Decode(&decoded); err != nil {
		return "", fmt.Errorf("decode knowledge report: %w", err)
	}
	report := knowledge.Report{Records: make([]knowledge.Record, 0, len(decoded.Records))}
	for _, r := range decoded.Records {
		rec := knowledge.Record{ID: r.ID, Kind: r.Kind, TargetKey: r.TargetKey, Outcome: r.Outcome, Observation: r.Observation}
		if r.Reason != nil {
			rec.Reason = *r.Reason
		}
		report.Records = append(report.Records, rec)
	}
	input := KnowledgeInput{file: inputFile, data: inputBytes, hash: hashBytes(inputBytes)}
	canonical, err := encodeKnowledgeReport(country, rel, input, report)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(data, canonical) {
		return "", fmt.Errorf("knowledge report differs from frozen input")
	}
	return hashBytes(data), nil
}

func encodeKnowledgeReport(country, rel string, input KnowledgeInput, report knowledge.Report) ([]byte, error) {
	if input.Empty() || hashBytes(input.data) != input.hash {
		return nil, fmt.Errorf("knowledge input hash mismatch or empty")
	}
	parsed, err := knowledge.ParseOptIn(country, input.data)
	if err != nil {
		return nil, fmt.Errorf("validate knowledge input: %w", err)
	}
	if !reflect.DeepEqual(parsed, input.file) {
		return nil, fmt.Errorf("knowledge input differs from frozen bytes")
	}
	if len(parsed.ValidityClaims) != 0 {
		return nil, fmt.Errorf("unsupported knowledge claim kind")
	}
	if err = report.Err(); err != nil {
		return nil, err
	}
	claims := make(map[string]knowledge.Claim, len(parsed.Claims))
	for _, c := range parsed.Claims {
		claims[c.ID] = c
	}
	result := knowledgeReportV2{Schema: 2, Country: country, Rel: rel, KnowledgeSHA256: input.hash, Records: make([]knowledgeReportRecord, 0, len(report.Records)), Decisions: make([][]any, 0, len(parsed.Decisions))}
	for _, d := range parsed.Decisions {
		result.Decisions = append(result.Decisions, []any{d.ID, d.Finding, d.Fingerprint, d.Semantics, d.FirstRel})
	}
	slices.SortFunc(result.Decisions, func(a, b []any) int { return strings.Compare(a[0].(string), b[0].(string)) })
	for _, r := range report.Records {
		claim, ok := claims[r.ID]
		if !ok || r.Kind != claim.Kind || r.TargetKey != claim.TargetKey {
			return nil, fmt.Errorf("knowledge record differs from frozen claim")
		}
		delete(claims, r.ID)
		rec := knowledgeReportRecord{ID: r.ID, Kind: r.Kind, TargetKey: r.TargetKey, Outcome: r.Outcome}
		switch r.Outcome {
		case knowledge.OutcomeApplied, knowledge.OutcomeRedundant:
			if r.Reason != "" || r.Observation != nil {
				return nil, fmt.Errorf("non-stale record has observation")
			}
		case knowledge.OutcomeStale:
			if r.Observation == nil || r.Reason == "" {
				return nil, fmt.Errorf("incomplete stale observation")
			}
			entry, e := knowledge.CanonicalClaim(claim)
			if e != nil {
				return nil, fmt.Errorf("canonical claim: %w", e)
			}
			expectedJSON, e := json.Marshal(entry)
			if e != nil {
				return nil, fmt.Errorf("encode canonical claim: %w", e)
			}
			entryJSON, e := json.Marshal(r.Observation.Entry)
			if e == nil && !bytes.Equal(expectedJSON, entryJSON) {
				return nil, fmt.Errorf("stale entry differs from frozen claim")
			}
			if e != nil {
				return nil, fmt.Errorf("encode claim: %w", e)
			}
			stateJSON, e := json.Marshal(r.Observation.State)
			if e != nil {
				return nil, fmt.Errorf("encode state: %w", e)
			}
			_, _, e = releasechange.KnowledgeStaleHashes(entryJSON, stateJSON, []string{"build", r.TargetKey, "knowledge_stale", r.ID + ":" + r.Reason})
			if e != nil {
				return nil, fmt.Errorf("verify stale observation: %w", e)
			}
			rec.Reason, rec.Observation = &r.Reason, r.Observation
		default:
			return nil, fmt.Errorf("unknown knowledge outcome")
		}
		result.Records = append(result.Records, rec)
	}
	if len(claims) != 0 {
		return nil, fmt.Errorf("missing knowledge records")
	}
	slices.SortFunc(result.Records, func(a, b knowledgeReportRecord) int { return strings.Compare(a.ID, b.ID) })
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("encode knowledge report: %w", err)
	}
	if len(data) > 16<<20 {
		return nil, fmt.Errorf("knowledge report exceeds limit")
	}
	return data, nil
}

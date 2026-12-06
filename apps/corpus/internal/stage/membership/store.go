package membership

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

type EvidenceRecord struct {
	DocumentKey string
	Stage       string
	ItemKey     string
	Support     SupportTuple
	State       string
}

func ValidateEvidence(record EvidenceRecord) error {
	return validateEvidence(record, false)
}

func AttributeEvidence(record EvidenceRecord) (EvidenceRecord, error) {
	if err := validateEvidence(record, false); err != nil {
		return record, err
	}
	if record.State != "current" {
		record.Stage, record.ItemKey = "discover", "vbpl:central"
	}
	return record, nil
}

func ParseSupportValue(support SupportTuple) (string, string, error) {
	kind, value := support.RuleKind, support.RuleValue
	if value == "" {
		return "", "", fmt.Errorf("empty %s evidence value", kind)
	}
	switch kind {
	case "agency", "term", "pinned":
		return "vbpl:central", value, nil
	case "named":
		return "vbpl:named:" + value, value, nil
	case "secondary_probe":
		key, id, ok := strings.CutLast(value, "|")
		n, err := strconv.Atoi(id)
		if !ok || err != nil || n <= 0 || strconv.Itoa(n) != id {
			return "", "", fmt.Errorf("invalid secondary evidence value %q", value)
		}
		if name, named := strings.CutPrefix(key, "chinhphu:named:"); named {
			if _, err := source.ParseNamedNumber(name); err != nil {
				return "", "", fmt.Errorf("invalid secondary evidence value %q: %w", value, err)
			}
		} else if keyword, keywordKey := strings.CutPrefix(key, "chinhphu:keyword:"); !keywordKey || keyword == "" {
			return "", "", fmt.Errorf("invalid secondary evidence value %q", value)
		}
		return key, id, nil
	case "relation":
		seed, raw, ok := strings.Cut(value, "|")
		country, rest, countryOK := strings.Cut(seed, ":")
		sourceName, id, sourceOK := strings.Cut(rest, ":")
		if !ok || !countryOK || !sourceOK || country == "" || sourceName != "vbpl" || id == "" || raw == "" {
			return "", "", fmt.Errorf("invalid relation evidence value %q", value)
		}
		return seed, raw, nil
	default:
		return "", "", fmt.Errorf("unknown evidence kind %q", kind)
	}
}

func validateEvidence(record EvidenceRecord, canonicalCarry bool) error {
	item, _, err := ParseSupportValue(record.Support)
	if err != nil {
		return err
	}
	stage := "discover"
	if record.Support.RuleKind == "relation" {
		stage = "expand"
	}
	switch record.State {
	case "current":
		if record.Stage != stage || record.ItemKey != item {
			return fmt.Errorf("invalid current evidence owner %s/%s", record.Stage, record.ItemKey)
		}
	case "retained", "removed":
		if canonicalCarry && (record.Stage != "discover" || record.ItemKey != "vbpl:central") {
			return fmt.Errorf("invalid carried evidence owner %s/%s", record.Stage, record.ItemKey)
		}
	default:
		return fmt.Errorf("invalid evidence state %q", record.State)
	}
	return nil
}

func UpsertDocument(ctx context.Context, q *store.Queries, runID int64, entry Entry) error {
	country, _, ok := strings.Cut(entry.DocumentKey, ":")
	if !ok {
		return fmt.Errorf("invalid document key %q", entry.DocumentKey)
	}
	err := q.UpsertRunDocument(ctx, store.UpsertRunDocumentParams{RunID: runID, DocumentKey: entry.DocumentKey, Country: country, Source: entry.Source, SourceID: entry.SourceID, Class: entry.Class, Disposition: entry.Disposition, RawNumber: entry.RawNumber, NormalizedNumber: entry.NormalizedNumber, ReplacementKey: entry.ReplacementKey})
	if err != nil {
		return fmt.Errorf("upsert run document: %w", err)
	}
	return nil
}

func RecordEvidence(ctx context.Context, q *store.Queries, runID int64, record EvidenceRecord) error {
	if err := validateEvidence(record, true); err != nil {
		return err
	}
	e := record.Support.Evidence
	err := q.InsertMembershipEvidence(ctx, store.InsertMembershipEvidenceParams{RunID: runID, DocumentKey: record.DocumentKey, Stage: record.Stage, ItemKey: record.ItemKey, RuleKind: record.Support.RuleKind, RuleValue: record.Support.RuleValue, QueryIdentity: e.QueryIdentity, Page: e.Page, ResponseSha256: e.ResponseSHA256, ArtifactHash: e.ArtifactHash, EvidencePath: e.Path, SupportState: record.State})
	if err != nil {
		return fmt.Errorf("record membership evidence: %w", err)
	}
	return nil
}

func ReadDocuments(ctx context.Context, q *store.Queries, runID int64) ([]Entry, error) {
	rows, err := q.ListRunDocuments(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("read run documents: %w", err)
	}
	evidence, err := q.ListMembershipEvidence(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("read membership evidence: %w", err)
	}
	supports := make(map[string][]SupportTuple)
	for _, row := range evidence {
		supports[row.DocumentKey] = append(supports[row.DocumentKey], SupportTuple{RuleKind: row.RuleKind, RuleValue: row.RuleValue, Evidence: EvidenceRef{QueryIdentity: row.QueryIdentity, Page: row.Page, ResponseSHA256: row.ResponseSha256, ArtifactHash: row.ArtifactHash, Path: row.EvidencePath}})
	}
	entries := make([]Entry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, Entry{DocumentKey: row.DocumentKey, Source: row.Source, SourceID: row.SourceID, Class: row.Class, Disposition: row.Disposition, RawNumber: row.RawNumber, NormalizedNumber: row.NormalizedNumber, ReplacementKey: row.ReplacementKey, Supports: MergeSupports(nil, supports[row.DocumentKey])})
	}
	return entries, nil
}

func ReadEvidence(ctx context.Context, q *store.Queries, runID int64) ([]EvidenceRecord, error) {
	rows, err := q.ListMembershipEvidence(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("read membership evidence: %w", err)
	}
	records := make([]EvidenceRecord, 0, len(rows))
	for _, row := range rows {
		records = append(records, EvidenceRecord{DocumentKey: row.DocumentKey, Stage: row.Stage, ItemKey: row.ItemKey, State: row.SupportState, Support: SupportTuple{RuleKind: row.RuleKind, RuleValue: row.RuleValue, Evidence: EvidenceRef{QueryIdentity: row.QueryIdentity, Page: row.Page, ResponseSHA256: row.ResponseSha256, ArtifactHash: row.ArtifactHash, Path: row.EvidencePath}}})
	}
	return records, nil
}

package discover

import (
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/lookup"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/internal/retrieval"
)

func TestNamedCandidates_NumberWhitespaceAndDates(t *testing.T) {
	number, date, other := "12  AB/2024", "2024-01-01", "2024-01-02"
	items := []lookup.Item{{SourceID: "1", RawNumber: &number, IssueDate: &date}, {SourceID: "2", RawNumber: &number}, {SourceID: "3", RawNumber: &number, IssueDate: &other}}
	entry := source.NamedNumber{Number: "12 AB/2024", Date: date}
	eligible, unresolved := namedCandidates(items, entry, retrieval.NormalizeNumberV3)
	oldEligible, oldUnresolved := namedCandidates(items, entry, retrieval.NormalizeNumberV2)
	if len(oldEligible) != 0 || len(oldUnresolved) != 0 {
		t.Fatalf("legacy eligible=%d unresolved=%d", len(oldEligible), len(oldUnresolved))
	}
	if len(eligible) != 1 || len(unresolved) != 1 {
		t.Fatalf("eligible=%d unresolved=%d", len(eligible), len(unresolved))
	}
}

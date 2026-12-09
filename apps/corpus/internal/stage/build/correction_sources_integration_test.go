//go:build integration

package build

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	sourcesStartQuote = "Nghị định này có hiệu lực từ ngày 1/1/2024"
	sourcesEndQuote   = "hết hiệu lực từ ngày 01 tháng 01 năm 2026"
)

func addTwoSourceDocuments(t *testing.T, f *loadFixture) {
	t.Helper()
	addValidityFixture(t, f, "1", "1/2024/NĐ-CP", "CHL", "2024-01-01", "2024-01-01", sourcesStartQuote+".")
	addValidityFixture(t, f, "2", "2/2025/NĐ-CP", "CHL", "2025-01-01", "2025-01-01", "Nghị định số 1/2024/NĐ-CP "+sourcesEndQuote+".")
}

func twoSourceLoadCorrection() source.Correction {
	from, to := "2024-01-01", "2026-01-01"
	return source.Correction{Key: "vn:vbpl:1", Number: "1/2024/NĐ-CP", Set: source.CorrectionSet{EffFrom: &from, EffTo: &to}, Reason: "test", Reviewed: "2026-11-10", Evidence: source.CorrectionEvidence{Sequence: []source.CorrectionEvidenceGroup{
		{Fields: []string{"eff_to"}, Key: "vn:vbpl:2", Anchor: "dieu-1", Quote: sourcesEndQuote},
		{Fields: []string{"eff_from"}, Anchor: "dieu-1", Quote: sourcesStartQuote},
	}}}
}

type loadedDecision struct {
	layer, version, before, after  string
	actor, anchor, quote, artifact *string
}

func loadedDecisions(t *testing.T, f *loadFixture, key string) []loadedDecision {
	t.Helper()
	rows, err := f.corpus.Query(context.Background(), `SELECT v.layer,v.rule_version,v.before::text,v.after::text,v.actor_key,v.anchor,v.quote,v.artifact_sha256 FROM validity_decision v JOIN document d ON d.id=v.document_id WHERE d.key=$1 ORDER BY v.ordinal`, key)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var result []loadedDecision
	for rows.Next() {
		var d loadedDecision
		if err = rows.Scan(&d.layer, &d.version, &d.before, &d.after, &d.actor, &d.anchor, &d.quote, &d.artifact); err != nil {
			t.Fatal(err)
		}
		result = append(result, d)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func extractHash(t *testing.T, f *loadFixture, key string) string {
	t.Helper()
	var hash string
	if err := f.corpus.QueryRow(context.Background(), `SELECT extract_sha256 FROM document WHERE key=$1`, key).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	return hash
}

func value(s *string) string {
	if s == nil {
		return "<null>"
	}
	return *s
}

func TestLoad_TwoSourceCorrectionHistory(t *testing.T) {
	f := fixture(t)
	addTwoSourceDocuments(t, f)
	codes := map[string]source.StatusCode{"CHL": {Class: "in_force", Current: true}}
	counts, err := Load(context.Background(), f.corpus, f.inventory(t), f.artifacts, f.recipes, codes, []source.Correction{twoSourceLoadCorrection()}, f.asOf())
	if err != nil {
		t.Fatal(err)
	}
	var from, to, basis string
	var current bool
	if err = f.corpus.QueryRow(context.Background(), `SELECT eff_from::text,eff_to::text,status_basis,is_current FROM document WHERE key='vn:vbpl:1'`).Scan(&from, &to, &basis, &current); err != nil || from != "2024-01-01" || to != "2026-01-01" || basis != "manual_correction" || !current {
		t.Fatalf("from=%s to=%s basis=%s current=%v err=%v", from, to, basis, current, err)
	}
	h := loadedDecisions(t, f, "vn:vbpl:1")
	if len(h) != 3 || h[0].layer != "source" || h[1].layer != "manual" || h[2].layer != "manual" || h[1].version != "validity/5" || h[2].version != "validity/5" {
		t.Fatalf("history=%+v", h)
	}
	if h[1].actor != nil || value(h[1].anchor) != "dieu-1" || value(h[1].quote) != sourcesStartQuote || value(h[1].artifact) != extractHash(t, f, "vn:vbpl:1") {
		t.Fatalf("start record=%+v", h[1])
	}
	if value(h[2].actor) != "vn:vbpl:2" || value(h[2].anchor) != "dieu-1" || value(h[2].quote) != sourcesEndQuote || value(h[2].artifact) != extractHash(t, f, "vn:vbpl:2") {
		t.Fatalf("end record=%+v", h[2])
	}
	if h[1].before != h[0].after || h[2].before != h[1].after || !strings.Contains(h[1].after, `"eff_to": null`) || !strings.Contains(h[1].after, `"status_basis": "manual_correction"`) || !strings.Contains(h[2].after, `"eff_to": "2026-01-01"`) {
		t.Fatalf("history chain=%+v", h)
	}
	engine := knowledgeEngine(t, f, counts)
	hits := []retrieval.Hit{{Identity: retrieval.Identity{Country: "vn", DocumentKey: "vn:vbpl:1"}}}
	if err = engine.LoadDecisions(context.Background(), hits); err != nil {
		t.Fatal(err)
	}
	served := hits[0].Stamp.Decisions
	if len(served) != 3 || served[1].Layer != "manual" || value(served[1].Quote) != sourcesStartQuote || served[1].ActorKey != nil || value(served[2].Quote) != sourcesEndQuote || value(served[2].ActorKey) != "vn:vbpl:2" {
		t.Fatalf("served decisions=%+v", served)
	}
	read, err := engine.Read(context.Background(), retrieval.ReadRequest{Release: f.run.Rel, Items: []retrieval.ReadItem{{Handle: "vn:vbpl:1"}}, WholeDocument: true, DocumentKey: "vn:vbpl:1"})
	if err != nil || len(read.Items) != 1 || read.Items[0].Document == nil {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	doc := read.Items[0].Document
	if doc.EffectiveFrom == nil || doc.EffectiveFrom.String() != "2024-01-01" || doc.EffectiveTo == nil || doc.EffectiveTo.String() != "2026-01-01" {
		t.Fatalf("read document=%+v", doc)
	}
}

func TestLoad_TwoSourceCorrectionFailureWritesNothing(t *testing.T) {
	f := fixture(t)
	addTwoSourceDocuments(t, f)
	c := twoSourceLoadCorrection()
	c.Evidence.Sequence[0].Quote = "không có trong văn bản"
	codes := map[string]source.StatusCode{"CHL": {Class: "in_force", Current: true}}
	if _, err := Load(context.Background(), f.corpus, f.inventory(t), f.artifacts, f.recipes, codes, []source.Correction{c}, f.asOf()); err == nil || !strings.Contains(err.Error(), "evidence not found") {
		t.Fatalf("load error=%v", err)
	}
	var documents, decisions int
	if err := f.corpus.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM document),(SELECT count(*) FROM validity_decision)`).Scan(&documents, &decisions); err != nil || documents != 0 || decisions != 0 {
		t.Fatalf("documents=%d decisions=%d err=%v", documents, decisions, err)
	}
}

func TestLoad_TwoSourceCorrectionUnavailableSource(t *testing.T) {
	f := fixture(t)
	addValidityFixture(t, f, "1", "1/2024/NĐ-CP", "CHL", "2024-01-01", "2024-01-01", sourcesStartQuote+".")
	f.fetch(t, "vn:vbpl:2")
	inv := f.inventory(t)
	inv.Version = 2
	inv.Membership.Entries = []membership.Entry{{DocumentKey: "vn:vbpl:1", Disposition: "active", Class: "primary", Source: "vbpl"}, {DocumentKey: "vn:vbpl:2", Disposition: "active", Class: "relation_context", Source: "vbpl"}}
	for i := range inv.Items {
		if inv.Items[i].Stage == "fetch" && inv.Items[i].ItemKey == "vn:vbpl:2" {
			inv.Items[i].State = "gap"
		}
	}
	inv.Gaps = append(inv.Gaps, InventoryGap{Stage: "fetch", ItemKey: "vn:vbpl:2", Kind: "source_unavailable"})
	codes := map[string]source.StatusCode{"CHL": {Class: "in_force", Current: true}}
	if _, err := Load(context.Background(), f.corpus, inv, f.artifacts, f.recipes, codes, []source.Correction{twoSourceLoadCorrection()}, f.asOf()); err != nil {
		t.Fatal(err)
	}
	var conflict bool
	var to *string
	var basis string
	var gaps int
	if err := f.corpus.QueryRow(context.Background(), `SELECT validity_conflict,eff_to::text,status_basis,(SELECT count(*) FROM coverage_gap WHERE kind='correction_evidence_unavailable') FROM document WHERE key='vn:vbpl:1'`).Scan(&conflict, &to, &basis, &gaps); err != nil || !conflict || to != nil || basis != "source_status" || gaps != 1 {
		t.Fatalf("conflict=%v to=%v basis=%s gaps=%d err=%v", conflict, to, basis, gaps, err)
	}
	h := loadedDecisions(t, f, "vn:vbpl:1")
	if len(h) != 2 || h[0].layer != "source" || h[1].version != "correction_unverified" || value(h[1].actor) != "vn:vbpl:2" {
		t.Fatalf("history=%+v", h)
	}
}

func TestLoad_LegacyCorrectionRecordUnchanged(t *testing.T) {
	f := fixture(t)
	addTwoSourceDocuments(t, f)
	to := "2026-01-01"
	c := source.Correction{Key: "vn:vbpl:1", Number: "1/2024/NĐ-CP", Set: source.CorrectionSet{EffTo: &to}, Reason: "test", Reviewed: "2026-11-10", Evidence: source.CorrectionEvidence{Key: "vn:vbpl:2", Anchor: "dieu-1", Quote: sourcesEndQuote}}
	codes := map[string]source.StatusCode{"CHL": {Class: "in_force", Current: true}}
	if _, err := Load(context.Background(), f.corpus, f.inventory(t), f.artifacts, f.recipes, codes, []source.Correction{c}, f.asOf()); err != nil {
		t.Fatal(err)
	}
	h := loadedDecisions(t, f, "vn:vbpl:1")
	const before = `{"eff_to": null, "eff_from": "2024-01-01", "is_current": true, "status_basis": "source_status", "status_class": "in_force", "validity_conflict": false}`
	const after = `{"eff_to": "2026-01-01", "eff_from": "2024-01-01", "is_current": true, "status_basis": "manual_correction", "status_class": "in_force", "validity_conflict": false}`
	if len(h) != 2 || h[0].layer != "source" || h[0].before != before || h[0].after != before {
		t.Fatalf("history=%+v", h)
	}
	manual := h[1]
	if manual.layer != "manual" || manual.before != before || manual.after != after || value(manual.actor) != "vn:vbpl:2" || value(manual.anchor) != "dieu-1" || value(manual.quote) != sourcesEndQuote || value(manual.artifact) != extractHash(t, f, "vn:vbpl:2") {
		t.Fatalf("manual record=%+v", manual)
	}
}

func TestCheckCorrections_TwoSourceCorrection(t *testing.T) {
	f := fixture(t)
	addTwoSourceDocuments(t, f)
	if err := loadValidityFixture(t, f, nil); err != nil {
		t.Fatal(err)
	}
	db, err := pgxpool.New(context.Background(), f.corpus.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	failures, err := CheckCorrections(context.Background(), db, []source.Correction{twoSourceLoadCorrection()})
	if err != nil || len(failures) != 0 {
		t.Fatalf("failures=%v err=%v", failures, err)
	}
	bad := twoSourceLoadCorrection()
	bad.Evidence.Sequence[0].Quote = "không có trong văn bản"
	failures, err = CheckCorrections(context.Background(), db, []source.Correction{bad})
	if err != nil || len(failures) != 1 || !strings.Contains(failures[0].Error(), "evidence not found") {
		t.Fatalf("failures=%v err=%v", failures, err)
	}
}

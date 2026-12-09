package build

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/source"
)

func TestCorrectionSources_HistoryRecordPerSource(t *testing.T) {
	a := testDoc("a", "A", "2099-01-01", "2099-01-01")
	a.extractHash = "target-hash"
	b := testDoc("b", "B", "2099-01-01", "2099-01-01")
	b.extractHash = "source-hash"
	var histories [][]validityDecision
	for _, reverse := range []bool{false, true} {
		c := twoSourceCorrection()
		if reverse {
			c.Evidence.Sequence[0], c.Evidence.Sequence[1] = c.Evidence.Sequence[1], c.Evidence.Sequence[0]
		}
		result, err := runValidity([]validityDocument{a, b}, nil, map[string]source.Correction{"a": c}, "2099-03-01")
		if err != nil {
			t.Fatal(err)
		}
		out := result.documents["a"]
		h := out.history
		if len(h) != 3 || h[0].layer != "source" {
			t.Fatalf("history=%+v", h)
		}
		first, second := h[1], h[2]
		if first.layer != "manual" || first.version != validityRulesVersion || first.actor != "" || first.anchor != "dieu-2" || first.quote != "start quote" || first.artifact != "target-hash" {
			t.Fatalf("first=%+v", first)
		}
		if !reflect.DeepEqual(first.before, h[0].after) || dateValue(first.after.From) != "2099-02-01" || first.after.To != nil || first.after.Basis != "manual_correction" {
			t.Fatalf("first values=%+v", first)
		}
		if second.layer != "manual" || second.actor != "b" || second.anchor != "dieu-2/khoan-2" || second.quote != "end quote" || second.artifact != "source-hash" {
			t.Fatalf("second=%+v", second)
		}
		if !reflect.DeepEqual(second.before, first.after) || dateValue(second.after.To) != "2099-06-01" || !reflect.DeepEqual(second.after, out.values) {
			t.Fatalf("second values=%+v final=%+v", second, out.values)
		}
		histories = append(histories, h)
	}
	if !reflect.DeepEqual(histories[0], histories[1]) {
		t.Fatal("source order changed history")
	}
}

func TestCorrectionSources_DerivedValuesAndHold(t *testing.T) {
	class := "expired"
	eligible := false
	c := source.Correction{Key: "a", Number: "A", Set: source.CorrectionSet{StatusClass: &class}, Eligible: &eligible, Hold: true, Reason: "why", Reviewed: "2099-01-01", Evidence: sourceGroups(
		source.CorrectionEvidenceGroup{Fields: []string{"eligible"}, Key: "b", Anchor: "dieu-1", Quote: "eligible text"},
		source.CorrectionEvidenceGroup{Fields: []string{"hold", "status_class"}, Anchor: "dieu-1", Quote: "class text"},
	)}
	docs := []validityDocument{testDoc("a", "A", "2099-01-01", "2099-01-01"), testDoc("b", "B", "2099-01-01", "2099-01-01")}
	result, err := runValidity(docs, nil, map[string]source.Correction{"a": c}, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	h := result.documents["a"].history
	if len(h) != 3 {
		t.Fatalf("history=%+v", h)
	}
	if v := h[1].after; h[1].quote != "class text" || v.Class != "expired" || v.Current || v.Basis != "manual_correction" || v.Conflict {
		t.Fatalf("class record=%+v", h[1])
	}
	if v := h[2].after; h[2].quote != "eligible text" || v.Class != "expired" || v.Current || v.Basis != "manual_correction" || !v.Conflict {
		t.Fatalf("eligible record=%+v", h[2])
	}
	holdOnly := source.Correction{Key: "a", Number: "A", Eligible: &eligible, Hold: true, Reason: "why", Reviewed: "2099-01-01", Evidence: sourceGroups(
		source.CorrectionEvidenceGroup{Fields: []string{"hold"}, URL: "https://example.org/hold", Quote: "hold text"},
		source.CorrectionEvidenceGroup{Fields: []string{"eligible"}, Anchor: "dieu-1", Quote: "eligible text"},
	)}
	result, err = runValidity(docs, nil, map[string]source.Correction{"a": holdOnly}, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	h = result.documents["a"].history
	if len(h) != 2 || h[1].quote != "eligible text" || !h[1].after.Current || !h[1].after.Conflict {
		t.Fatalf("hold-only history=%+v", h)
	}
	if result.counts.review["correction_external"] != 1 || result.reviews[0].sentences[0] != "hold text" {
		t.Fatalf("reviews=%+v", result.reviews)
	}
}

func TestCorrectionSources_ExternalSourcesEachReviewed(t *testing.T) {
	c := twoSourceCorrection()
	c.Evidence = sourceGroups(
		source.CorrectionEvidenceGroup{Fields: []string{"eff_to"}, URL: "https://example.org/end", Quote: "end text"},
		source.CorrectionEvidenceGroup{Fields: []string{"eff_from"}, URL: "https://example.org/start", Quote: "start text"},
	)
	result, err := runValidity([]validityDocument{testDoc("a", "A", "2099-01-01", "2099-01-01")}, nil, map[string]source.Correction{"a": c}, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	var sentences []string
	for _, r := range result.reviews {
		if r.kind == "correction_external" {
			if r.proposed == nil || r.proposed.Key != "a" {
				t.Fatalf("review=%+v", r)
			}
			sentences = append(sentences, r.sentences...)
		}
	}
	if strings.Join(sentences, "|") != "start text|end text" {
		t.Fatalf("sentences=%v", sentences)
	}
	h := result.documents["a"].history
	if len(h) != 3 || h[1].anchor != "external:https://example.org/start" || h[2].anchor != "external:https://example.org/end" || h[1].artifact != "" || h[2].artifact != "" {
		t.Fatalf("history=%+v", h)
	}
}

func TestCorrectionSources_IntermediateIntervalIsOnlyHistory(t *testing.T) {
	d := testDoc("a", "A", "2099-01-01", "2099-01-01")
	d.to, d.rawTo = "2099-03-01", "2099-03-01"
	from, to := "2099-04-01", "2099-05-01"
	c := twoSourceCorrection()
	c.Set = source.CorrectionSet{EffFrom: &from, EffTo: &to}
	result, err := runValidity([]validityDocument{d, testDoc("b", "B", "2099-01-01", "2099-01-01")}, nil, map[string]source.Correction{"a": c}, "2099-06-01")
	if err != nil {
		t.Fatal(err)
	}
	h := result.documents["a"].history
	if len(h) != 3 || dateValue(h[1].after.From) != from || dateValue(h[1].after.To) != "2099-03-01" || dateValue(h[2].after.To) != to {
		t.Fatalf("history=%+v", h)
	}
}

func TestCorrectionSources_InvalidCombinedInterval(t *testing.T) {
	d := testDoc("a", "A", "2099-01-01", "2099-01-01")
	d.to, d.rawTo = "2099-12-01", "2099-12-01"
	from, to := "2099-06-01", "2099-03-01"
	c := twoSourceCorrection()
	c.Set = source.CorrectionSet{EffFrom: &from, EffTo: &to}
	if _, err := validateCorrections([]source.Correction{c}, twoSourceDocs()); err == nil || !strings.Contains(err.Error(), "invalid interval") {
		t.Fatalf("validate error=%v", err)
	}
	if _, err := runValidity([]validityDocument{d}, nil, map[string]source.Correction{"a": c}, "2099-06-01"); err == nil || !strings.Contains(err.Error(), "invalid interval") {
		t.Fatalf("apply error=%v", err)
	}
}

func TestCorrectionSources_RedundancyReportedOncePerCorrection(t *testing.T) {
	d := testDoc("a", "A", "2099-01-01", "2099-02-01")
	d.to, d.rawTo = "2099-06-01", "2099-06-01"
	result, err := runValidity([]validityDocument{d}, nil, map[string]source.Correction{"a": twoSourceCorrection()}, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if result.counts.review["correction_redundant"] != 1 || len(result.documents["a"].history) != 3 {
		t.Fatalf("reviews=%+v history=%+v", result.reviews, result.documents["a"].history)
	}
}

func TestCorrectionSources_OperativeDateNeedsEverySource(t *testing.T) {
	target := testDoc("t", "1/2020/NĐ-CP", "2020-01-01", "2020-01-01")
	actor := testDoc("a", "2/2099/NĐ-CP", "2099-01-01", "2099-02-01")
	actor.article = testArticle("1/2/2099", replacement(target.number, "1/1/2020"))
	from, to := "2099-03-01", "2099-09-01"
	c := source.Correction{Key: "a", Number: actor.number, Set: source.CorrectionSet{EffFrom: &from, EffTo: &to}, Reason: "why", Reviewed: "2099-01-01", Evidence: sourceGroups(
		source.CorrectionEvidenceGroup{Fields: []string{"eff_from"}, Anchor: "dieu-1", Quote: "start"},
		source.CorrectionEvidenceGroup{Fields: []string{"eff_to"}, Key: "b", Anchor: "dieu-1", Quote: "end"},
	)}
	docs := map[string]correctionDocument{"a": {number: actor.number, provisions: map[string]string{"dieu-1": "start"}}}
	l := twoSourceLoader("b")
	entries, held, err := l.validateCorrectionGaps([]source.Correction{c}, docs)
	if err != nil || len(held) != 1 {
		t.Fatalf("held=%v err=%v", held, err)
	}
	result, err := runValidity([]validityDocument{target, actor}, nil, entries, "2099-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if got := dateValue(result.documents["t"].values.To); got != "2099-02-01" {
		t.Fatalf("target end=%s, want the source operative date", got)
	}
}

func TestCorrectionSources_HistoryOverflowFails(t *testing.T) {
	docs := []validityDocument{testDoc("a", "1/2020/NĐ-CP", "2020-01-01", "2020-01-01")}
	var relations []validityRelation
	for i := 1; i <= 4; i++ {
		actor := testDoc(fmt.Sprintf("b%d", i), fmt.Sprintf("%d/2021/NĐ-CP", i+1), "2021-01-01", "2021-02-01")
		actor.article = testArticle("1/2/2021", "")
		docs = append(docs, actor)
		relations = append(relations, validityRelation{source: actor.key, target: "a", kind: "replaces", method: "vbpl_diagram", id: int64(i)})
	}
	class, from, to := "in_force", "2020-01-01", "2098-01-01"
	eligible := true
	single := source.Correction{Key: "a", Number: "1/2020/NĐ-CP", Set: source.CorrectionSet{StatusClass: &class, EffFrom: &from, EffTo: &to}, Eligible: &eligible, Reason: "why", Reviewed: "2099-01-01", Evidence: source.CorrectionEvidence{Anchor: "dieu-1", Quote: "one source"}}
	result, err := runValidity(docs, relations, map[string]source.Correction{"a": single}, "2099-01-01")
	if err != nil || len(result.documents["a"].history) != 6 {
		t.Fatalf("history=%+v err=%v", result.documents["a"].history, err)
	}
	split := single
	split.Evidence = sourceGroups(
		source.CorrectionEvidenceGroup{Fields: []string{"status_class"}, Anchor: "dieu-1", Quote: "class"},
		source.CorrectionEvidenceGroup{Fields: []string{"eff_from"}, Key: "b1", Anchor: "dieu-1", Quote: "start"},
		source.CorrectionEvidenceGroup{Fields: []string{"eff_to"}, Key: "b2", Anchor: "dieu-1", Quote: "end"},
		source.CorrectionEvidenceGroup{Fields: []string{"eligible"}, Key: "b3", Anchor: "dieu-1", Quote: "eligible"},
	)
	if _, err = runValidity(docs, relations, map[string]source.Correction{"a": split}, "2099-01-01"); err == nil || !strings.Contains(err.Error(), "history exceeds 8") {
		t.Fatalf("overflow error=%v", err)
	}
}

func TestCorrectionSources_EngineRefusesMalformedEvidence(t *testing.T) {
	c := twoSourceCorrection()
	c.Evidence.Sequence = c.Evidence.Sequence[:1]
	if _, err := runValidity([]validityDocument{testDoc("a", "A", "2099-01-01", "2099-01-01")}, nil, map[string]source.Correction{"a": c}, "2099-03-01"); err == nil {
		t.Fatal("applied a correction with an uncovered action")
	}
}

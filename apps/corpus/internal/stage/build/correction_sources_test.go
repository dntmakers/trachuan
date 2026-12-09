package build

import (
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
)

func twoSourceCorrection() source.Correction {
	from, to := "2099-02-01", "2099-06-01"
	return source.Correction{Key: "a", Number: "A", Set: source.CorrectionSet{EffFrom: &from, EffTo: &to}, Reason: "two sources", Reviewed: "2099-01-01", Evidence: source.CorrectionEvidence{Sequence: []source.CorrectionEvidenceGroup{
		{Fields: []string{"eff_to"}, Key: "b", Anchor: "dieu-2/khoan-2", Quote: "end quote"},
		{Fields: []string{"eff_from"}, Anchor: "dieu-2", Quote: "start quote"},
	}}}
}

func twoSourceDocs() map[string]correctionDocument {
	return map[string]correctionDocument{
		"a": {number: "A", provisions: map[string]string{"dieu-2": "the start quote here"}},
		"b": {number: "B", provisions: map[string]string{"dieu-2/khoan-2": "the end quote here"}},
		"c": {number: "C", provisions: map[string]string{"dieu-1": "third text"}},
	}
}

func twoSourceLoader(unavailable ...string) loader {
	l := loader{members: map[string]membership.Entry{}}
	for _, key := range []string{"a", "b", "c"} {
		l.members[key] = membership.Entry{DocumentKey: key, Disposition: "active"}
	}
	for _, key := range unavailable {
		l.gaps = append(l.gaps, InventoryGap{Stage: "fetch", ItemKey: key, Kind: "source_unavailable"})
	}
	return l
}

func sourceGroups(groups ...source.CorrectionEvidenceGroup) source.CorrectionEvidence {
	return source.CorrectionEvidence{Sequence: groups}
}

func TestCorrectionSources_ValidateEverySource(t *testing.T) {
	if _, err := validateCorrections([]source.Correction{twoSourceCorrection()}, twoSourceDocs()); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*source.Correction, map[string]correctionDocument){
		"bad first quote":  func(c *source.Correction, _ map[string]correctionDocument) { c.Evidence.Sequence[1].Quote = "absent" },
		"bad second quote": func(c *source.Correction, _ map[string]correctionDocument) { c.Evidence.Sequence[0].Quote = "absent" },
		"stale anchor":     func(c *source.Correction, _ map[string]correctionDocument) { c.Evidence.Sequence[0].Anchor = "dieu-9" },
		"blank quote":      func(c *source.Correction, _ map[string]correctionDocument) { c.Evidence.Sequence[0].Quote = " " },
		"absent source":    func(_ *source.Correction, docs map[string]correctionDocument) { delete(docs, "b") },
		"absent target":    func(_ *source.Correction, docs map[string]correctionDocument) { delete(docs, "a") },
		"uncovered action": func(c *source.Correction, _ map[string]correctionDocument) {
			c.Evidence.Sequence = c.Evidence.Sequence[:1]
		},
		"duplicate action": func(c *source.Correction, _ map[string]correctionDocument) {
			c.Evidence.Sequence[1].Fields = []string{"eff_from", "eff_to"}
		},
		"key on external": func(c *source.Correction, _ map[string]correctionDocument) {
			c.Evidence.Sequence[0].Anchor, c.Evidence.Sequence[0].URL = "", "https://example.org/law"
		},
		"invalid interval": func(c *source.Correction, _ map[string]correctionDocument) {
			early := "2099-01-15"
			c.Set.EffTo = &early
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, docs := twoSourceCorrection(), twoSourceDocs()
			modify(&c, docs)
			if _, err := validateCorrections([]source.Correction{c}, docs); err == nil {
				t.Fatal("accepted invalid correction")
			}
		})
	}
}

func TestCorrectionSources_AcceptedShapes(t *testing.T) {
	class, from, to := "expired", "2099-02-01", "2099-06-01"
	eligible := false
	docs := map[string]correctionDocument{
		"a": {number: "A", provisions: map[string]string{"dieu-1": "first text", "dieu-2": "second text"}},
		"b": {number: "B", provisions: map[string]string{"dieu-1": "other text"}},
	}
	entry := func(set source.CorrectionSet, eligible *bool, hold bool, evidence source.CorrectionEvidence) source.Correction {
		return source.Correction{Key: "a", Number: "A", Set: set, Eligible: eligible, Hold: hold, Reason: "why", Reviewed: "2099-01-01", Evidence: evidence}
	}
	for name, c := range map[string]source.Correction{
		"two quotes from one document": entry(source.CorrectionSet{EffFrom: &from, EffTo: &to}, nil, false, sourceGroups(
			source.CorrectionEvidenceGroup{Fields: []string{"eff_to"}, Anchor: "dieu-2", Quote: "second"},
			source.CorrectionEvidenceGroup{Fields: []string{"eff_from"}, Anchor: "dieu-1", Quote: "first"})),
		"one source for several fields": entry(source.CorrectionSet{EffFrom: &from, EffTo: &to}, nil, false, sourceGroups(
			source.CorrectionEvidenceGroup{Fields: []string{"eff_to", "eff_from"}, Key: "b", Anchor: "dieu-1", Quote: "other"})),
		"all five actions": entry(source.CorrectionSet{StatusClass: &class, EffFrom: &from, EffTo: &to}, &eligible, true, sourceGroups(
			source.CorrectionEvidenceGroup{Fields: []string{"hold", "status_class"}, Anchor: "dieu-1", Quote: "first"},
			source.CorrectionEvidenceGroup{Fields: []string{"eff_from"}, Anchor: "dieu-2", Quote: "second"},
			source.CorrectionEvidenceGroup{Fields: []string{"eligible", "eff_to"}, Key: "b", Anchor: "dieu-1", Quote: "other"})),
		"hold only": entry(source.CorrectionSet{}, nil, true, sourceGroups(
			source.CorrectionEvidenceGroup{Fields: []string{"hold"}, Key: "b", Anchor: "dieu-1", Quote: "other"})),
		"external source": entry(source.CorrectionSet{EffFrom: &from, EffTo: &to}, nil, false, sourceGroups(
			source.CorrectionEvidenceGroup{Fields: []string{"eff_to"}, URL: "https://example.org/law", Quote: "not in the corpus"},
			source.CorrectionEvidenceGroup{Fields: []string{"eff_from"}, Anchor: "dieu-1", Quote: "first"})),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := validateCorrections([]source.Correction{c}, docs)
			if err != nil || len(got) != 1 {
				t.Fatalf("got=%v err=%v", got, err)
			}
		})
	}
}

func TestCorrectionSources_UnavailableSourceAppliesNothing(t *testing.T) {
	l := twoSourceLoader("b")
	docs := twoSourceDocs()
	delete(docs, "b")
	entries, held, err := l.validateCorrectionGaps([]source.Correction{twoSourceCorrection()}, docs)
	if err != nil || len(entries) != 0 || len(held) != 1 {
		t.Fatalf("entries=%v held=%v err=%v", entries, held, err)
	}
	result, err := runValidity([]validityDocument{testDoc("a", "A", "2099-01-01", "2099-01-01")}, nil, entries, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.recordCorrectionGaps(&result, held); err != nil {
		t.Fatal(err)
	}
	got := result.documents["a"]
	if !got.values.Conflict || dateValue(got.values.From) != "2099-01-01" || got.values.To != nil || got.values.Basis != "source_status" {
		t.Fatalf("values=%+v", got.values)
	}
	if len(got.history) != 2 || got.history[1].version != "correction_unverified" || got.history[1].actor != "b" {
		t.Fatalf("history=%+v", got.history)
	}
	gaps := l.gaps[1:]
	if len(gaps) != 1 || gaps[0].Kind != "correction_evidence_unavailable" || !strings.Contains(gaps[0].Detail, `"missing_document_key":"b"`) {
		t.Fatalf("gaps=%+v", gaps)
	}
}

func TestCorrectionSources_UnavailableSourceCannotHideInvalidSource(t *testing.T) {
	for name, modify := range map[string]func(*source.Correction){
		"bad quote":              func(c *source.Correction) { c.Evidence.Sequence[1].Quote = "absent" },
		"stale anchor":           func(c *source.Correction) { c.Evidence.Sequence[1].Anchor = "dieu-9" },
		"other missing document": func(c *source.Correction) { c.Evidence.Sequence[1].Key = "z" },
		"number mismatch":        func(c *source.Correction) { c.Number = "Z" },
		"invalid interval": func(c *source.Correction) {
			early := "2099-01-15"
			c.Set.EffTo = &early
		},
		"unavailable first source": func(c *source.Correction) {
			c.Evidence.Sequence = []source.CorrectionEvidenceGroup{
				{Fields: []string{"eff_from"}, Key: "b", Anchor: "dieu-1", Quote: "start"},
				{Fields: []string{"eff_to"}, Key: "c", Anchor: "dieu-1", Quote: "absent"},
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := twoSourceLoader("b")
			docs := twoSourceDocs()
			delete(docs, "b")
			c := twoSourceCorrection()
			modify(&c)
			if _, _, err := l.validateCorrectionGaps([]source.Correction{c}, docs); err == nil {
				t.Fatal("accepted an invalid source beside an unavailable one")
			}
		})
	}
}

func TestCorrectionSources_EveryUnavailableSourceReported(t *testing.T) {
	l := twoSourceLoader("b", "c")
	c := twoSourceCorrection()
	c.Evidence.Sequence[1].Key = "c"
	entries, held, err := l.validateCorrectionGaps([]source.Correction{c}, map[string]correctionDocument{"a": {number: "A", provisions: map[string]string{}}})
	if err != nil || len(entries) != 0 || len(held) != 1 {
		t.Fatalf("entries=%v held=%v err=%v", entries, held, err)
	}
	result, err := runValidity([]validityDocument{testDoc("a", "A", "2099-01-01", "2099-01-01")}, nil, entries, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.recordCorrectionGaps(&result, held); err != nil {
		t.Fatal(err)
	}
	gaps := l.gaps[2:]
	if len(gaps) != 2 || !strings.Contains(gaps[0].Detail, `"missing_document_key":"c"`) || !strings.Contains(gaps[1].Detail, `"missing_document_key":"b"`) {
		t.Fatalf("gaps=%+v", gaps)
	}
	if result.counts.review["correction_evidence_unavailable"] != 2 {
		t.Fatalf("reviews=%+v", result.reviews)
	}
	h := result.documents["a"].history
	if len(h) != 2 || h[1].version != "correction_unverified" || h[1].actor != "c" || !result.documents["a"].values.Conflict {
		t.Fatalf("history=%+v", h)
	}
}

func TestCorrectionSources_SharedUnavailableDocumentReportedOnce(t *testing.T) {
	l := twoSourceLoader("b")
	c := twoSourceCorrection()
	c.Evidence.Sequence[1].Key = "b"
	_, held, err := l.validateCorrectionGaps([]source.Correction{c}, map[string]correctionDocument{"a": {number: "A", provisions: map[string]string{}}})
	if err != nil || len(held) != 1 {
		t.Fatalf("held=%v err=%v", held, err)
	}
	result, err := runValidity([]validityDocument{testDoc("a", "A", "2099-01-01", "2099-01-01")}, nil, nil, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.recordCorrectionGaps(&result, held); err != nil || len(l.gaps) != 2 {
		t.Fatalf("gaps=%+v err=%v", l.gaps, err)
	}
}

func TestCorrectionSources_TargetUnavailableVerifiesPresentSources(t *testing.T) {
	l := twoSourceLoader("a")
	docs := twoSourceDocs()
	delete(docs, "a")
	entries, held, err := l.validateCorrectionGaps([]source.Correction{twoSourceCorrection()}, docs)
	if err != nil || len(entries) != 0 || len(held) != 1 {
		t.Fatalf("entries=%v held=%v err=%v", entries, held, err)
	}
	result, err := runValidity(nil, nil, entries, "2099-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.recordCorrectionGaps(&result, held); err != nil || len(l.gaps) != 2 || !strings.Contains(l.gaps[1].Detail, `"missing_document_key":"a"`) {
		t.Fatalf("gaps=%+v err=%v", l.gaps, err)
	}
	bad := twoSourceCorrection()
	bad.Evidence.Sequence[0].Quote = "absent"
	fresh := twoSourceLoader("a")
	if _, _, err = fresh.validateCorrectionGaps([]source.Correction{bad}, docs); err == nil {
		t.Fatal("accepted a bad quote in a present source")
	}
}

func TestCheckCorrections_LoadsEverySource(t *testing.T) {
	legacy := source.Correction{Key: "d", Number: "D", Hold: true, Reason: "why", Reviewed: "2099-01-01", Evidence: source.CorrectionEvidence{Key: "e", Anchor: "dieu-1", Quote: "text"}}
	malformed := twoSourceCorrection()
	malformed.Key = "f"
	malformed.Evidence.Sequence = malformed.Evidence.Sequence[:1]
	if got := correctionKeys([]source.Correction{twoSourceCorrection(), legacy, malformed}); strings.Join(got, ",") != "a,b,d,e,f" {
		t.Fatalf("keys=%v", got)
	}
	if failures := checkCorrections([]source.Correction{twoSourceCorrection()}, twoSourceDocs()); len(failures) != 0 {
		t.Fatalf("failures=%v", failures)
	}
	bad := twoSourceCorrection()
	bad.Evidence.Sequence[0].Quote = "absent"
	if failures := checkCorrections([]source.Correction{bad, malformed}, twoSourceDocs()); len(failures) != 2 || !strings.Contains(failures[0].Error(), "evidence not found") {
		t.Fatalf("failures=%v", failures)
	}
}

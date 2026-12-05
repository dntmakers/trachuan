package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestCheck_StaleRecordCarriesCompleteDependencyObservation(t *testing.T) {
	db := corpus()
	claim := effectClaim(t, db)
	claim.ActingDepends.NumberNorm = "older-number"
	first, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(first.Records) != 1 || first.Records[0].Reason != ReasonNumberNorm {
		t.Fatalf("first report=%+v err=%v", first, err)
	}
	if first.Records[0].ObservationSHA256 == "" {
		t.Fatal("stale record has no in-memory observation digest")
	}
	db.texts[11] = "later target text changed"
	second, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(second.Records) != 1 {
		t.Fatalf("second report=%+v err=%v", second, err)
	}
	if first.Records[0].ObservationSHA256 == second.Records[0].ObservationSHA256 {
		t.Fatalf("observation did not include later dependency changes: %s", second.Records[0].ObservationSHA256)
	}
}

func TestCheck_ObservationRemainsInMemoryButLegacyJSONBytesDoNotChange(t *testing.T) {
	db := corpus()
	claim := effectClaim(t, db)
	claim.ActingDepends.NumberNorm = "older-number"
	report, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(report.Records) != 1 || report.Records[0].ObservationSHA256 == "" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	encoded, err := json.Marshal(report.Records)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"effect-mau","kind":"provision_effect","target_key":"vn:vbpl:1","outcome":"stale","reason":"number_norm"}]`
	if string(encoded) != want {
		t.Fatalf("legacy report bytes = %s, want %s", encoded, want)
	}
}

func TestCheck_ObservationIgnoresInternalDocumentRenumbering(t *testing.T) {
	db := corpus()
	claim := effectClaim(t, db)
	claim.ActingDepends.NumberNorm = "older-number"
	before, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(before.Records) != 1 {
		t.Fatalf("before report=%+v err=%v", before, err)
	}
	acting := db.documents[actingKey]
	acting.ID = 102
	db.documents[actingKey] = acting
	target := db.documents[targetKey]
	target.ID = 101
	db.documents[targetKey] = target
	db.provisions = map[int64][]Provision{
		101: {{ID: 110, NodeID: "t-chuong", Anchor: "chuong-1", Heading: "Chương một"}, {ID: 111, ParentID: id64(110), NodeID: "t-dieu", Anchor: "dieu-5", Heading: "Điều năm"}},
		102: {{ID: 120, NodeID: "a-dieu", Anchor: "dieu-30", Heading: "Điều ba mươi"}, {ID: 121, ParentID: id64(120), NodeID: "a-khoan", Anchor: "dieu-30/khoan-2"}},
	}
	db.texts = map[int64]string{110: "", 111: "Văn bản đích.", 120: "Toàn văn điều.", 121: "Khoản 2. " + quote}
	after, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(after.Records) != 1 {
		t.Fatalf("after report=%+v err=%v", after, err)
	}
	if before.Records[0].ObservationSHA256 != after.Records[0].ObservationSHA256 {
		t.Fatalf("internal renumbering changed observation: %s != %s", before.Records[0].ObservationSHA256, after.Records[0].ObservationSHA256)
	}
}

func TestCheck_ObservationIgnoresUnrelatedClaimsAndDecisions(t *testing.T) {
	db := corpus()
	claim := effectClaim(t, db)
	claim.ActingDepends.NumberNorm = "older-number"
	base, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(base.Records) != 1 {
		t.Fatalf("base report=%+v err=%v", base, err)
	}
	unrelated := claim
	unrelated.ID = "unrelated"
	unrelated.ActingKey = "vn:vbpl:missing"
	withUnrelated, err := Check(context.Background(), db, File{
		Decisions: []ReviewDecision{{ID: "decision"}},
		Claims:    []Claim{claim, unrelated},
	})
	if err != nil || len(withUnrelated.Records) != 2 {
		t.Fatalf("report with unrelated entries=%+v err=%v", withUnrelated, err)
	}
	if base.Records[0].ObservationSHA256 != withUnrelated.Records[0].ObservationSHA256 {
		t.Fatalf("unrelated entries changed observation: %s != %s", base.Records[0].ObservationSHA256, withUnrelated.Records[0].ObservationSHA256)
	}
}

func TestCheck_ObservationReadsPresentDependenciesAfterAbsence(t *testing.T) {
	db := corpus()
	claim := effectClaim(t, db)
	claim.ActingKey = "vn:vbpl:missing"
	claim.ActingAnchor = "missing-anchor"
	claim.ActingDepends.NumberNorm = "older-number"
	first, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(first.Records) != 1 || first.Records[0].Reason != ReasonDocumentAbsent {
		t.Fatalf("first report=%+v err=%v", first, err)
	}
	firstDigest := first.Records[0].ObservationSHA256
	db.texts[11] = "new target text"
	second, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(second.Records) != 1 || second.Records[0].Reason != ReasonDocumentAbsent {
		t.Fatalf("second report=%+v err=%v", second, err)
	}
	if firstDigest == second.Records[0].ObservationSHA256 {
		t.Fatalf("present dependency was not observed after absent document: %s", second.Records[0].ObservationSHA256)
	}
}

func TestCheck_ObservationReadErrorsAreErrors(t *testing.T) {
	db := corpus()
	claim := effectClaim(t, db)
	claim.Contract++
	if _, err := Check(context.Background(), observationFailingDB{db}, File{Claims: []Claim{claim}}); err == nil || !strings.Contains(err.Error(), "provision text read failed") {
		t.Fatalf("err = %v, want provision text read failure", err)
	}
}

type observationFailingDB struct{ *fakeDB }

func (observationFailingDB) ProvisionText(context.Context, int64) (string, error) {
	return "", errors.New("provision text read failed")
}

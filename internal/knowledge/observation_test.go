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
	firstJSON, err := json.Marshal(first.Records[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(firstJSON), `"observation_sha256":"sha256:`) {
		t.Fatalf("stale record has no observation digest: %s", firstJSON)
	}
	db.texts[11] = "later target text changed"
	second, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(second.Records) != 1 {
		t.Fatalf("second report=%+v err=%v", second, err)
	}
	secondJSON, err := json.Marshal(second.Records[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(firstJSON) == string(secondJSON) {
		t.Fatalf("observation did not include later dependency changes: %s", secondJSON)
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
	firstJSON, err := json.Marshal(first.Records[0])
	if err != nil {
		t.Fatal(err)
	}
	db.texts[11] = "new target text"
	second, err := Check(context.Background(), db, File{Claims: []Claim{claim}})
	if err != nil || len(second.Records) != 1 || second.Records[0].Reason != ReasonDocumentAbsent {
		t.Fatalf("second report=%+v err=%v", second, err)
	}
	secondJSON, err := json.Marshal(second.Records[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(firstJSON) == string(secondJSON) {
		t.Fatalf("present dependency was not observed after absent document: %s", secondJSON)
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

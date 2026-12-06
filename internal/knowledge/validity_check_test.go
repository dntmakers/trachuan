package knowledge

import (
	"context"
	"fmt"
	"testing"
)

const secondValiditySource = "vn:vbpl:3"

func validityClaimWithTwoSources(t *testing.T, db *fakeDB) ValidityClaim {
	t.Helper()
	db.texts[21] = "Phân loại expired và hiệu lực đến 21/10/2024, theo quy định."
	db.documents[secondValiditySource] = Document{ID: 3, Key: secondValiditySource, Number: "3/2099/ND-CP", NumberNorm: "3/2099/nd-cp", TextSource: "source_tree", TextComplete: true, SourceURL: "https://example.test/second"}
	db.provisions[3] = []Provision{{ID: 30, NodeID: "c-dieu", Anchor: "dieu-1", Heading: "Điều một"}}
	db.texts[30] = "Phân loại expired và hiệu lực đến 21/10/2024, theo quy định."
	target, err := Depends(context.Background(), db, targetKey, "dieu-5")
	if err != nil {
		t.Fatal(err)
	}
	first, err := Depends(context.Background(), db, actingKey, "dieu-30/khoan-2")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Depends(context.Background(), db, secondValiditySource, "dieu-1")
	if err != nil {
		t.Fatal(err)
	}
	return ValidityClaim{
		ID: "validity-mau", Position: 1, TargetKey: targetKey, TargetAnchor: "dieu-5", StatusClass: "expired",
		EffTo: sp("2024-10-21"), Contract: 1, TargetDepends: target,
		Evidence: []ValidityEvidence{
			{Key: actingKey, Anchor: "dieu-30/khoan-2", Fields: []string{"status_class"}, Quote: "Phân loại expired", Depends: first},
			{Key: secondValiditySource, Anchor: "dieu-1", Fields: []string{"eff_to"}, Quote: "21/10/2024", Dates: map[string]string{"eff_to": "21/10/2024"}, Depends: second},
		},
	}
}

func TestCheck_ValidityCompetingPhaseFailures(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(*fakeDB, *ValidityClaim)
		reason string
	}{
		{
			name: "target incomplete precedes evidence document absent",
			edit: func(db *fakeDB, _ *ValidityClaim) {
				doc := db.documents[targetKey]
				doc.TextComplete = false
				db.documents[targetKey] = doc
				delete(db.documents, secondValiditySource)
			},
			reason: ReasonIncomplete,
		},
		{
			name: "target text dependency precedes evidence number dependency",
			edit: func(_ *fakeDB, claim *ValidityClaim) {
				claim.TargetDepends.TextSHA256 = Hash("changed")
				claim.Evidence[1].Depends.NumberNorm = "changed"
			},
			reason: ReasonText,
		},
		{
			name: "phase one precedes phase two",
			edit: func(db *fakeDB, claim *ValidityClaim) {
				doc := db.documents[targetKey]
				doc.TextComplete = false
				db.documents[targetKey] = doc
				claim.Evidence[1].Depends.NumberNorm = "changed"
			},
			reason: ReasonIncomplete,
		},
		{
			name: "phase one precedes phase three",
			edit: func(db *fakeDB, _ *ValidityClaim) {
				doc := db.documents[targetKey]
				doc.TextComplete = false
				db.documents[targetKey] = doc
				doc = db.documents[secondValiditySource]
				doc.SourceURL = ""
				db.documents[secondValiditySource] = doc
			},
			reason: ReasonIncomplete,
		},
		{
			name: "phase one precedes phase four",
			edit: func(db *fakeDB, claim *ValidityClaim) {
				doc := db.documents[targetKey]
				doc.TextComplete = false
				db.documents[targetKey] = doc
				claim.Evidence[1].Quote = "missing date quote"
			},
			reason: ReasonIncomplete,
		},
		{
			name: "phase two precedes phase three",
			edit: func(db *fakeDB, claim *ValidityClaim) {
				claim.TargetDepends.TextSHA256 = Hash("changed")
				doc := db.documents[actingKey]
				doc.SourceURL = ""
				db.documents[actingKey] = doc
			},
			reason: ReasonText,
		},
		{
			name: "phase two precedes phase four",
			edit: func(_ *fakeDB, claim *ValidityClaim) {
				claim.TargetDepends.TextSHA256 = Hash("changed")
				claim.Evidence[1].Quote = "missing date quote"
			},
			reason: ReasonText,
		},
		{
			name: "phase three precedes phase four",
			edit: func(db *fakeDB, claim *ValidityClaim) {
				doc := db.documents[actingKey]
				doc.SourceURL = ""
				db.documents[actingKey] = doc
				claim.Evidence[1].Quote = "missing date quote"
			},
			reason: ReasonSourceURL,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := corpus()
			claim := validityClaimWithTwoSources(t, db)
			test.edit(db, &claim)
			report, err := Check(context.Background(), db, File{ValidityClaims: []ValidityClaim{claim}})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.ValidityRecords) != 1 || report.ValidityRecords[0].Reason != test.reason {
				t.Fatalf("validity records = %+v, want reason %q", report.ValidityRecords, test.reason)
			}
		})
	}
}

func TestCheck_ValidityStalePrecedence(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(*fakeDB, *ValidityClaim)
		reason string
	}{
		{
			name: "contract precedes dependencies and source URL",
			edit: func(_ *fakeDB, claim *ValidityClaim) {
				claim.Contract = 9
				claim.TargetDepends.NumberNorm = "changed"
			},
			reason: ReasonContract,
		},
		{
			name: "number precedes text source",
			edit: func(_ *fakeDB, claim *ValidityClaim) {
				claim.TargetDepends.NumberNorm = "changed"
				claim.Evidence[0].Depends.TextSource = "ocr"
			},
			reason: ReasonNumberNorm,
		},
		{
			name: "dependencies precede source URL",
			edit: func(_ *fakeDB, claim *ValidityClaim) {
				claim.Evidence[0].Depends.TextSHA256 = Hash("changed")
			},
			reason: ReasonText,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := corpus()
			claim := validValidityClaim(t, db)
			test.edit(db, &claim)
			report, err := Check(context.Background(), db, File{ValidityClaims: []ValidityClaim{claim}})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.ValidityRecords) != 1 || report.ValidityRecords[0].Reason != test.reason {
				t.Fatalf("validity records = %+v, want reason %q", report.ValidityRecords, test.reason)
			}
		})
	}
}

func TestCheck_ValidityQuoteAndDateErrorsAfterVerifiedDependencies(t *testing.T) {
	db := corpus()
	claim := validValidityClaim(t, db)
	db.documents[actingKey] = Document{ID: 2, Key: actingKey, Number: "2/2099/ND-CP", NumberNorm: "2/2099/nd-cp", TextSource: "pdf_text", TextComplete: true, SourceURL: "https://example.test/source"}
	claim.Evidence[0].Dates["eff_to"] = "1/10/2024"
	report, err := Check(context.Background(), db, File{ValidityClaims: []ValidityClaim{claim}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ValidityRecords) != 0 || len(report.Problems) != 1 {
		t.Fatalf("report = %+v", report)
	}
	if err = report.Err(); err == nil {
		t.Fatal("expected quote/date validation error")
	}
}

func TestCheck_ValidityAppliedUsesSeparateRows(t *testing.T) {
	for _, contract := range []int{1, 2} {
		t.Run(fmt.Sprintf("contract_%d", contract), func(t *testing.T) {
			db := corpus()
			claim := validValidityClaim(t, db)
			claim.Contract = contract
			db.documents[actingKey] = Document{ID: 2, Key: actingKey, Number: "2/2099/ND-CP", NumberNorm: "2/2099/nd-cp", TextSource: "pdf_text", TextComplete: true, SourceURL: "https://example.test/source"}
			report, err := Check(context.Background(), db, File{ValidityClaims: []ValidityClaim{claim}})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Records) != 0 || len(report.Rows) != 0 {
				t.Fatalf("validity claim entered relation results: %+v", report)
			}
			if len(report.ValidityRecords) != 1 || report.ValidityRecords[0].Outcome != OutcomeApplied || len(report.ValidityRows) != 1 {
				t.Fatalf("validity results = %+v / %+v; problems = %+v", report.ValidityRecords, report.ValidityRows, report.Problems)
			}
			if report.ValidityRows[0].TargetProvisionID != 11 || report.ValidityRows[0].Sources[0].SourceURL != "https://example.test/source" {
				t.Fatalf("validity row = %+v", report.ValidityRows[0])
			}
		})
	}
}

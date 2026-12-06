package knowledge

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCheckWithObservations_RejectsBrokenTree(t *testing.T) {
	for _, broken := range []string{"duplicate", "missing_parent", "cycle"} {
		t.Run(broken, func(t *testing.T) {
			db := corpus()
			claim := effectClaim(t, db)
			claim.Contract++
			switch broken {
			case "duplicate":
				db.provisions[1] = append(db.provisions[1], db.provisions[1][0])
			case "missing_parent":
				db.provisions[1][1].ParentID = id64(999)
			case "cycle":
				db.provisions[1][0].ParentID = id64(11)
			}
			if _, err := CheckWithObservations(context.Background(), db, File{Claims: []Claim{claim}}); err == nil {
				t.Fatal("accepted invalid tree")
			}
		})
	}
}

func TestCheckWithObservations_FrozenState(t *testing.T) {
	for _, kind := range []string{KindEffect, KindRelation} {
		t.Run(kind, func(t *testing.T) {
			db := corpus()
			claim := relationClaim(t, db)
			if kind == KindEffect {
				claim = effectClaim(t, db)
			}
			claim.Reviewed = Reviewed{Date: "2099-01-01", By: "owner", Method: "human"}
			claim.ActingAnchor = "missing"
			claim.ActingDepends.Ancestors = []Ancestor{{Anchor: "missing-parent", HeadingSHA256: Hash("old")}, {Anchor: "dieu-30", HeadingSHA256: Hash("old")}}
			delete(db.documents, targetKey)
			db.baseline = []string{targetKey}
			report, err := CheckWithObservations(context.Background(), db, File{Claims: []Claim{claim}})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Records) != 1 || report.Records[0].Reason != ReasonDocumentAbsent {
				t.Fatalf("records: %+v", report.Records)
			}
			observation := report.Records[0].Observation
			if observation == nil {
				t.Fatal("missing observation")
			}
			state, err := json.Marshal(observation.State)
			if err != nil {
				t.Fatal(err)
			}
			var tuple []any
			if err = json.Unmarshal(state, &tuple); err != nil {
				t.Fatal(err)
			}
			docs := tuple[2].([]any)
			absent := docs[0].([]any)
			if absent[1] != "absent" || absent[2] != nil || absent[5] != true {
				t.Fatalf("absent document: %s", state)
			}
			provisions := tuple[3].([]any)
			acting := provisions[len(provisions)-1].([]any)
			refs := acting[7].([]any)
			if acting[2] != "anchor_absent" || len(refs) != 2 || refs[0].([]any)[1] != "anchor_absent" || refs[1].([]any)[1] != "present" {
				t.Fatalf("references: %s", state)
			}
			if kind == KindEffect && provisions[0].([]any)[2] != "document_absent" {
				t.Fatalf("target: %s", state)
			}
			if kind == KindRelation && len(provisions) != 1 {
				t.Fatalf("relation provisions: %s", state)
			}
		})
	}
}

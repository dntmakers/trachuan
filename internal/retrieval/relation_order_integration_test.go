//go:build integration

package retrieval

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRelationOrder_OpenAndDraftRejectDuplicateFinalKey(t *testing.T) {
	db, engine, embedder := fixture(t)
	ctx := context.Background()
	draft := engine.Release()
	draft.RetrievalRecipe.Abstention.Threshold = nil
	draft.RetrievalRecipe.Abstention.CalibrationSHA256 = ""
	type row struct {
		key, method, digit string
		ordinal            int
	}
	for _, tc := range []struct {
		name string
		rows []row
		want string
	}{
		{"automatic rows from different hashes", []row{{"vn:2", "text_rule/1", "a", 1}, {"vn:2", "vbpl_diagram", "b", 1}}, `("vn:2", 1, 1)`},
		{"reviewed rows from different hashes", []row{{"vn:2", "reviewed", "0", 4}, {"vn:2", "reviewed", "f", 4}}, `("vn:2", 0, 4)`},
		{"reviewed method sets share a lane", []row{{"vn:2", "reviewed", "a", 0}, {"vn:2", "reviewed,vbpl_diagram", "b", 0}}, `("vn:2", 0, 0)`},
		{"first duplicate in byte order", []row{{"vn:a", "reviewed", "a", 0}, {"vn:a", "reviewed", "b", 0}, {"vn:Z", "text_rule/1", "a", 7}, {"vn:Z", "text_rule/1", "b", 7}, {"vn:Z", "text_rule/1", "a", 9}, {"vn:Z", "vbpl_diagram", "b", 9}}, `("vn:Z", 1, 7)`},
		{"equal ordinals in different lanes", []row{{"vn:2", "reviewed", "a", 1}, {"vn:2", "text_rule/1", "b", 1}}, ""},
		{"equal ordinals in different sources", []row{{"vn:2", "text_rule/1", "a", 1}, {"vn:3", "text_rule/1", "a", 1}}, ""},
		{"different ordinals in one lane", []row{{"vn:2", "text_rule/1", "a", 1}, {"vn:2", "text_rule/1", "b", 2}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(ctx, `DELETE FROM relation`); err != nil {
				t.Fatal(err)
			}
			for i, r := range tc.rows {
				_, err := db.Exec(ctx, `INSERT INTO relation(id,target_document_id,source_key,target_key,source_number,target_number,kind,raw_code,raw_label,evidence,method,artifact_sha256,ordinal) VALUES($1,1,$2,'vn:1','n','n','cites','','','',$3,$4,$5)`, i+1, r.key, r.method, strings.Repeat(r.digit, 64), r.ordinal)
				if err != nil {
					t.Fatal(err)
				}
			}
			_, openErr := Open(ctx, db, embedder, fixtureOptions())
			_, draftErr := OpenDraft(ctx, db, embedder, draft, fixtureOptions())
			for name, err := range map[string]error{"Open": openErr, "OpenDraft": draftErr} {
				if tc.want == "" && err != nil {
					t.Fatalf("%s rejected a unique final key: %v", name, err)
				}
				if tc.want != "" && (!errors.Is(err, errDuplicateRelationOrder) || err.Error() != "invalid release metadata: duplicate relation order key "+tc.want) {
					t.Fatalf("%s error = %v, want the duplicate %s", name, err, tc.want)
				}
			}
		})
	}
}

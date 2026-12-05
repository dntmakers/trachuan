//go:build integration

package retrieval

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestCollect_ValidityConflictNotInPrimaryGroup(t *testing.T) {
	db, e, _ := fixture(t)
	if _, err := db.Exec(context.Background(), `UPDATE document SET validity_conflict=true WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	no := false
	for _, mode := range []Mode{"exact", "ann"} {
		a := collectFixture(t, e, Request{Query: "ngân hàng", Mode: mode, InForceOnly: &no}, Depths{10, 10})
		for _, arm := range [][]Candidate{a.Primary.Dense, a.Primary.Lexical, a.Primary.Members, a.Primary.RawANN} {
			for _, c := range arm {
				if c.Identity.DocumentKey == "vn:1" {
					t.Fatalf("conflict in primary %s", mode)
				}
			}
		}
		for name, arm := range map[string][]Candidate{"dense": a.NonCurrent.Dense, "lexical": a.NonCurrent.Lexical} {
			found := false
			for _, c := range arm {
				if c.Identity.DocumentKey == "vn:1" {
					found = true
					validity, _ := stamp(c.Document, a)
					if validity.Current || !validity.Unresolved {
						t.Fatalf("%s %s conflict stamp: %+v", mode, name, validity)
					}
				}
			}
			if !found {
				t.Fatalf("conflict missing from %s non-current %s", name, mode)
			}
		}

		a = collectFixture(t, e, Request{Query: "ngân hàng", Mode: mode, AsOf: &Date{2021, time.January, 1}}, Depths{10, 10})
		found := false
		for _, c := range a.Primary.Dense {
			if c.Identity.DocumentKey == "vn:1" {
				found = true
			}
		}
		if !found {
			t.Fatalf("conflict missing from dated results %s", mode)
		}
	}
}

func TestHit_CarriesClassSourceAndDecisions(t *testing.T) {
	db, e, _ := fixture(t)
	ctx := context.Background()
	_, err := db.Exec(ctx, `UPDATE document SET class='secondary',source='chinhphu',validity_conflict=true WHERE id=1;
 INSERT INTO validity_decision(document_id,ordinal,layer,rule_version,before,after) VALUES (1,2,'manual','2','{"status_class":"in_force","is_current":true,"status_basis":"source_status","eff_from":null,"eff_to":null,"validity_conflict":false}','{"status_class":"in_force","is_current":true,"status_basis":"source_status","eff_from":null,"eff_to":null,"validity_conflict":false}'),(1,1,'source','1','{"status_class":"in_force","is_current":true,"status_basis":"source_status","eff_from":null,"eff_to":null,"validity_conflict":false}','{"status_class":"in_force","is_current":true,"status_basis":"source_status","eff_from":null,"eff_to":null,"validity_conflict":false}')`)
	if err != nil {
		t.Fatal(err)
	}
	no := false
	for _, date := range []*Date{nil, {2021, time.January, 1}} {
		result, err := e.Search(ctx, Request{Query: "ngân hàng", Mode: "exact", InForceOnly: &no, AsOf: date})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, hits := range [][]Hit{result.Hits, result.NonCurrent} {
			for _, hit := range hits {
				if hit.Identity.DocumentKey == "vn:1" {
					found = true
					if hit.Class != "secondary" || hit.Source != "chinhphu" || len(hit.Stamp.Decisions) != 2 || hit.Stamp.Decisions[0].Ordinal != 1 || hit.Stamp.Decisions[1].Ordinal != 2 || hit.Stamp.Unresolved != (date == nil || hit.Stamp.StatusClass == "unknown") {
						t.Fatalf("hit: %+v", hit)
					}
				}
			}
		}
		if !found {
			t.Fatal("missing hit")
		}
	}
	if _, updateErr := db.Exec(ctx, `UPDATE document SET class='relation_context',number_norm='50/2024/TT-NHNN' WHERE id=1`); updateErr != nil {
		t.Fatal(updateErr)
	}
	result, searchErr := e.Search(ctx, Request{Query: "ngân hàng 50/2024/TT-NHNN", Mode: "exact", InForceOnly: &no})
	if searchErr != nil {
		t.Fatal(searchErr)
	}
	for _, hit := range result.NonCurrent {
		if hit.Identity.DocumentKey == "vn:1" {
			if hit.Class != "relation_context" {
				t.Fatalf("routed hit class = %q", hit.Class)
			}
			return
		}
	}
	t.Fatal("missing routed context hit")
}

func TestLoadDecisions_ShapedHits(t *testing.T) {
	db, e, _ := fixture(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO validity_decision(document_id,ordinal,layer,rule_version,before,after) VALUES (1,1,'source','1','{"status_class":"in_force","is_current":true,"status_basis":"source_status","eff_from":null,"eff_to":null,"validity_conflict":false}','{"status_class":"in_force","is_current":true,"status_basis":"source_status","eff_from":null,"eff_to":null,"validity_conflict":false}')`); err != nil {
		t.Fatal(err)
	}
	recipe := e.Release().RetrievalRecipe
	arms := collectFixture(t, e, Request{Query: "ngân hàng", Mode: "exact"}, Depths{recipe.DenseDepth, recipe.LexicalDepth})
	response, err := Shape(arms, recipe, 8, "hybrid")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.LoadDecisions(ctx, response.Hits, response.NonCurrent); err != nil {
		t.Fatal(err)
	}
	for _, hit := range response.Hits {
		if hit.Identity.DocumentKey == "vn:1" {
			if len(hit.Stamp.Decisions) != 1 || hit.Stamp.Decisions[0].Layer != "source" {
				t.Fatalf("decisions: %+v", hit.Stamp.Decisions)
			}
			return
		}
	}
	t.Fatal("missing hit")
}

func TestSearch_ExplicitDatePagingStableAcrossClockChange(t *testing.T) {
	ctx := context.Background()
	asOf := Date{2021, time.January, 1}
	for _, mode := range []Mode{"exact", "ann"} {
		t.Run(string(mode), func(t *testing.T) {
			_, engine, _ := fixture(t)
			request := Request{Query: "ngân hàng", Mode: mode, Limit: 50, AsOf: &asOf}
			baseline, err := engine.Search(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			candidateRequest := Request{Query: request.Query, Mode: mode, AsOf: &asOf}
			before := collectFixture(t, engine, candidateRequest, Depths{engine.release.RetrievalRecipe.DenseDepth, engine.release.RetrievalRecipe.LexicalDepth})
			if len(baseline.Hits) < 2 {
				t.Fatalf("fixture needs multiple primary hits, got %d", len(baseline.Hits))
			}

			pagedRequest := request
			pagedRequest.Limit = 1
			var cursor string
			var paged []Hit
			for page := 0; ; page++ {
				pagedRequest.Cursor = cursor
				response, searchErr := engine.Search(ctx, pagedRequest)
				if searchErr != nil {
					t.Fatal(searchErr)
				}
				notices := 0
				for _, gap := range response.Gaps {
					if gap.Kind == "historical_document_dates" {
						notices++
					}
				}
				if notices != 1 {
					t.Fatalf("page %d historical notice count = %d, gaps %+v", page, notices, response.Gaps)
				}
				for _, hit := range response.Hits {
					if hit.Stamp.AsOf == nil || *hit.Stamp.AsOf != asOf {
						t.Fatalf("page %d lost explicit date on %s: %+v", page, hit.Identity.DocumentKey, hit.Stamp)
					}
					paged = append(paged, hit)
				}
				cursor = response.NextCursor
				if cursor == "" {
					break
				}
				if page == 0 {
					engine.options.Now = func() time.Time { return time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC) }
				}
			}

			after := collectFixture(t, engine, candidateRequest, Depths{engine.release.RetrievalRecipe.DenseDepth, engine.release.RetrievalRecipe.LexicalDepth})
			for _, arms := range []struct {
				name   string
				before []Candidate
				after  []Candidate
			}{
				{"primary dense", before.Primary.Dense, after.Primary.Dense},
				{"primary lexical", before.Primary.Lexical, after.Primary.Lexical},
				{"non-current dense", before.NonCurrent.Dense, after.NonCurrent.Dense},
				{"non-current lexical", before.NonCurrent.Lexical, after.NonCurrent.Lexical},
			} {
				if !reflect.DeepEqual(arms.before, arms.after) {
					t.Errorf("%s candidates changed across clock: before=%+v after=%+v", arms.name, arms.before, arms.after)
				}
			}
			if len(paged) != len(baseline.Hits) {
				t.Fatalf("paged hits = %d, baseline = %d", len(paged), len(baseline.Hits))
			}
			for i := range baseline.Hits {
				if paged[i].Identity != baseline.Hits[i].Identity || paged[i].Score != baseline.Hits[i].Score {
					t.Fatalf("rank %d changed: paged=%+v %.12f baseline=%+v %.12f", i+1, paged[i].Identity, paged[i].Score, baseline.Hits[i].Identity, baseline.Hits[i].Score)
				}
			}
		})
	}
}

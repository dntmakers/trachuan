//go:build integration

package discover

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func (f *seedFixture) secondaryRun(rel string, keywords ...string) stage.Run {
	f.t.Helper()
	r := f.run(rel, 1)
	list := source.List{Country: "vn", VBPL: source.VBPLSources{SelectionVersion: 1}, Chinhphu: source.ChinhphuSources{IssuerPolicyVersion: 1, CentralIssuerForms: []string{"Chính phủ"}, Keywords: keywords}}
	data, err := json.Marshal(list)
	if err != nil {
		f.t.Fatal(err)
	}
	r.Snapshot.SourceList = data
	snap, err := json.Marshal(r.Snapshot)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err = f.db.Exec(f.ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, r.ID, snap); err != nil {
		f.t.Fatal(err)
	}
	return r
}
func (f *seedFixture) secondaryItem(r stage.Run, keyword string, candidates ...secondaryCandidate) {
	f.t.Helper()
	f.secondaryRuleItem(r, "chinhphu:keyword:"+keyword, source.ChinhphuSources{Keywords: []string{keyword}}, candidates...)
}
func (f *seedFixture) secondaryRuleItem(r stage.Run, key string, rules source.ChinhphuSources, candidates ...secondaryCandidate) {
	f.t.Helper()
	f.secondaryReportItem(r, key, rules, true, candidates...)
}
func (f *seedFixture) secondaryReportItem(r stage.Run, key string, rules source.ChinhphuSources, stable bool, candidates ...secondaryCandidate) {
	f.t.Helper()
	definition, err := secondaryItem(key, rules)
	if err != nil {
		f.t.Fatal(err)
	}
	report := secondaryReport{Version: 1, Definition: definition, QueryIdentity: secondaryIdentity(definition), Stable: stable, Candidates: candidates}
	recipe := stage.RecipeHash("test", r.Rel, key)
	art, err := f.env.Artifacts.PublishContent(f.ctx, "discover", recipe, func(dir string) error {
		for _, c := range candidates {
			if writeErr := writeJSON(dir, "candidate-"+c.ID+".json", c); writeErr != nil {
				return writeErr
			}
		}
		return writeJSON(dir, "secondary.json", report)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	var id int64
	err = f.db.QueryRow(f.ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('discover',$1,$2,$3,$4,$5) RETURNING id`, key, art.InputHash, recipe, art.Path, art.SHA256).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err = f.db.Exec(f.ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id) VALUES ($1,'discover',$2,'done',0,$3)`, r.ID, key, id); err != nil {
		f.t.Fatal(err)
	}
}
func TestCeiling_RunWideOverflowFailsDiscover_Integration(t *testing.T) {
	f := newSeedFixture(t)
	r := f.secondaryRun("20990111", "a", "b")
	f.secondaryItem(r, "a", secondaryCandidate{ID: "1"}, secondaryCandidate{ID: "2"})
	f.secondaryItem(r, "b", secondaryCandidate{ID: "2"}, secondaryCandidate{ID: "3"})
	tx, err := f.db.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.ctx) }()
	got, err := New(nil, WithCandidateCeiling(2)).Finalize(f.ctx, f.env, tx, r)
	if err != nil || got.Code != "secondary_candidate_ceiling" || len(got.EvidenceRefs) != 2 {
		t.Fatalf("failure=%+v err=%v", got, err)
	}
	scope, err := store.New(tx).GetRunScope(f.ctx, r.ID)
	if err == nil && scope.SeedsSnapshot != nil {
		t.Fatal("published seeds on overflow")
	}
}
func TestSupport_PerQueryTuplesSurviveSupersession_Integration(t *testing.T) {
	f := newSeedFixture(t)
	candidate := secondaryCandidate{ID: "1", State: "seed_primary", PrimaryID: "2", Number: "142/2026/NĐ-CP", Issuer: "central", IssuerForm: "Chính phủ", Date: "2026-04-30"}
	p := f.secondaryRun("20990112", "a", "b")
	f.item(p, "vbpl:central", true)
	f.secondaryItem(p, "a", candidate)
	f.secondaryItem(p, "b", candidate)
	mustFinalize(t, f, p)
	if err := membership.PublishPhase(f.ctx, store.New(f.db), p.ID, membership.Final, f.read(p).Entries); err != nil {
		t.Fatal(err)
	}
	r := f.secondaryRun("20990113", "a", "b")
	f.item(r, "vbpl:central", true)
	f.secondaryItem(r, "a", candidate)
	candidate.State = "incomplete"
	f.secondaryReportItem(r, "chinhphu:keyword:b", source.ChinhphuSources{Keywords: []string{"b"}}, false, candidate)
	mustFinalize(t, f, r)
	got := f.read(r)
	if len(got.Entries) != 2 || got.Entries[0].Disposition != "active" || got.Entries[1].Disposition != "active" || len(got.Entries[0].Supports) != 2 || len(got.Entries[1].Supports) != 2 {
		t.Fatal("independent support lost")
	}
	records, err := membership.ReadEvidence(f.ctx, store.New(f.db), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, record := range records {
		states[record.Support.RuleValue] = record.State
		if record.State == "retained" && (record.Stage != "discover" || record.ItemKey != "vbpl:central") {
			t.Fatalf("retained owner = %s/%s", record.Stage, record.ItemKey)
		}
	}
	if states["chinhphu:keyword:a|1"] != "current" || states["chinhphu:keyword:b|1"] != "retained" {
		t.Fatalf("states=%v", states)
	}
}

func TestSecondarySeed_AlsoCreatesSecondaryMember_Integration(t *testing.T) {
	f := newSeedFixture(t)
	r := f.secondaryRun("20990114", "a")
	f.item(r, "vbpl:central", true)
	f.secondaryItem(r, "a", secondaryCandidate{ID: "1", State: "seed_primary", PrimaryID: "2", Number: "42", Issuer: "central", IssuerForm: "Chính phủ", Date: "2026-04-30"})
	mustFinalize(t, f, r)
	active := map[string]membership.Entry{}
	for _, entry := range f.read(r).Active {
		active[entry.DocumentKey] = entry
	}
	for _, key := range []string{"vn:chinhphu:1", "vn:vbpl:2"} {
		if len(active[key].Supports) == 0 {
			t.Fatalf("missing member or support %s: %+v", key, active)
		}
	}
}

func TestSupport_RemovedQueryCarriesBothSources_Integration(t *testing.T) {
	f := newSeedFixture(t)
	candidate := secondaryCandidate{ID: "1", State: "seed_primary", PrimaryID: "2", Number: "42", Issuer: "central", IssuerForm: "Chính phủ", Date: "2026-04-30"}
	p := f.secondaryRun("20990121", "gone", "stays")
	f.item(p, "vbpl:central", true)
	f.secondaryItem(p, "gone", candidate)
	f.secondaryItem(p, "stays", candidate)
	mustFinalize(t, f, p)
	if err := membership.PublishPhase(f.ctx, store.New(f.db), p.ID, membership.Final, f.read(p).Entries); err != nil {
		t.Fatal(err)
	}
	before, err := membership.ReadEvidence(f.ctx, store.New(f.db), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := f.secondaryRun("20990122", "stays")
	f.item(r, "vbpl:central", true)
	f.secondaryItem(r, "stays", candidate)
	mustFinalize(t, f, r)
	mustFinalize(t, f, r)
	after, err := membership.ReadEvidence(f.ctx, store.New(f.db), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var carried int
	for _, got := range after {
		if got.Support.RuleValue != "chinhphu:keyword:gone|1" {
			continue
		}
		carried++
		if got.State != "removed" || got.Stage != "discover" || got.ItemKey != "vbpl:central" {
			t.Fatalf("invalid carry: %+v", got)
		}
		found := false
		for _, old := range before {
			if old.DocumentKey == got.DocumentKey && reflect.DeepEqual(old.Support, got.Support) {
				found = true
			}
		}
		if !found {
			t.Fatalf("support changed: %+v", got)
		}
	}
	if carried != 2 || len(after) != 4 {
		t.Fatalf("carried=%d records=%d", carried, len(after))
	}
	var obsolete int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM run_item WHERE run_id=$1 AND item_key='chinhphu:keyword:gone'`, r.ID).Scan(&obsolete); err != nil || obsolete != 0 {
		t.Fatalf("obsolete=%d err=%v", obsolete, err)
	}
}

func TestSupport_RemovedNamedQueriesAndConfiguration_Integration(t *testing.T) {
	for _, tc := range []struct {
		name string
		all  bool
	}{
		{"71/2025/QH15", false},
		{"367/QĐ-TTg@2026-02-28", false},
		{"71/2025/QH15", true},
	} {
		t.Run(fmt.Sprintf("%s-all=%t", tc.name, tc.all), func(t *testing.T) {
			f := newSeedFixture(t)
			candidate := secondaryCandidate{ID: "1", State: "seed_primary", PrimaryID: "2", Number: "42", Issuer: "central", IssuerForm: "Chính phủ", Date: "2026-04-30"}
			p := f.secondaryRun("20990121", "stays")
			list, err := source.Parse(p.Snapshot.SourceList)
			if err != nil {
				t.Fatal(err)
			}
			list.Chinhphu.NamedNumbers = []string{tc.name}
			p.Snapshot.SourceList, err = json.Marshal(list)
			if err != nil {
				t.Fatal(err)
			}
			snap, err := json.Marshal(p.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.db.Exec(f.ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, p.ID, snap); err != nil {
				t.Fatal(err)
			}
			f.item(p, "vbpl:central", true)
			key := "chinhphu:named:" + tc.name
			f.secondaryRuleItem(p, key, source.ChinhphuSources{NamedNumbers: []string{tc.name}}, candidate)
			f.secondaryItem(p, "stays", candidate)
			mustFinalize(t, f, p)
			if err = membership.PublishPhase(f.ctx, store.New(f.db), p.ID, membership.Final, f.read(p).Entries); err != nil {
				t.Fatal(err)
			}
			before, err := membership.ReadEvidence(f.ctx, store.New(f.db), p.ID)
			if err != nil {
				t.Fatal(err)
			}
			var r stage.Run
			if tc.all {
				r = f.run("20990122", 1)
			} else {
				r = f.secondaryRun("20990122", "stays")
			}
			f.item(r, "vbpl:central", true)
			if !tc.all {
				f.secondaryItem(r, "stays", candidate)
			}
			mustFinalize(t, f, r)
			mustFinalize(t, f, r)
			after, err := membership.ReadEvidence(f.ctx, store.New(f.db), r.ID)
			if err != nil {
				t.Fatal(err)
			}
			var carries int
			for _, got := range after {
				if got.Support.RuleValue != key+"|1" {
					continue
				}
				carries++
				if got.ItemKey != "vbpl:central" || got.Stage != "discover" || got.State != "removed" {
					t.Fatalf("carry=%+v", got)
				}
				found := false
				for _, old := range before {
					if old.DocumentKey == got.DocumentKey && reflect.DeepEqual(old.Support, got.Support) {
						found = true
					}
				}
				if !found {
					t.Fatalf("changed tuple: %+v", got)
				}
			}
			var obsolete int
			if err = f.db.QueryRow(f.ctx, `SELECT count(*) FROM run_item WHERE run_id=$1 AND item_key=$2`, r.ID, key).Scan(&obsolete); err != nil || obsolete != 0 || carries != 2 {
				t.Fatalf("obsolete=%d carries=%d err=%v", obsolete, carries, err)
			}
			if tc.all {
				if err = f.db.QueryRow(f.ctx, `SELECT count(*) FROM run_item WHERE run_id=$1 AND stage='discover' AND item_key LIKE 'chinhphu:%'`, r.ID).Scan(&obsolete); err != nil || obsolete != 0 {
					t.Fatalf("secondary items=%d err=%v", obsolete, err)
				}
			}
			if len(after) != 4 {
				t.Fatalf("record count=%d", len(after))
			}
		})
	}
}

func TestSupport_RemovedQueryIncompleteCentralRetainsVBPL_Integration(t *testing.T) {
	f := newSeedFixture(t)
	p := f.secondaryRun("20990121", "gone")
	f.item(p, "vbpl:central", true)
	f.secondaryItem(p, "gone", secondaryCandidate{ID: "1", State: "seed_primary", PrimaryID: "2", Number: "42", Issuer: "central", IssuerForm: "Chính phủ", Date: "2026-04-30"})
	mustFinalize(t, f, p)
	if err := membership.PublishPhase(f.ctx, store.New(f.db), p.ID, membership.Final, f.read(p).Entries); err != nil {
		t.Fatal(err)
	}
	r := f.run("20990122", 1)
	f.item(r, "vbpl:central", false)
	mustFinalize(t, f, r)
	records, err := membership.ReadEvidence(f.ctx, store.New(f.db), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.DocumentKey == "vn:vbpl:2" {
			if record.State != "retained" || record.Stage != "discover" || record.ItemKey != "vbpl:central" {
				t.Fatalf("record=%+v", record)
			}
			return
		}
	}
	t.Fatal("missing retained VBPL evidence")
}

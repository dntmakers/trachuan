package run

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestOptedInPolicyCountRefused(t *testing.T) {
	registry := detector.MigrationRegistryHash()
	one := stage.GapMigration{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}
	for name, policy := range map[string]*stage.GapPolicy{
		"empty list":  {RegistrySHA256: registry, Migrations: []stage.GapMigration{}},
		"two entries": {RegistrySHA256: registry, Migrations: []stage.GapMigration{one, {Name: "knowledge-stale/2", Kind: "knowledge_stale", Mode: "observe"}}},
	} {
		t.Run("freeze "+name, func(t *testing.T) {
			for _, existing := range []bool{false, true} {
				if _, err := freezeStartSnapshot(stage.Snapshot{GapPolicy: policy}, nil, existing, func(stage.Snapshot) map[string]string { return map[string]string{} }); err == nil {
					t.Errorf("accepted for existing=%v", existing)
				}
			}
		})
		t.Run("start "+name, func(t *testing.T) {
			deps := Deps{
				Stages:     []string{"discover"},
				RecipesFor: func(stage.Snapshot) map[string]string { return map[string]string{} },
				SourceList: []byte(`[]`),
				GapPolicy:  policy,
			}
			err := Start(context.Background(), deps, "vn", "20261110", "", "")
			if err == nil || !strings.Contains(err.Error(), "gap policy") {
				t.Fatalf("Start() error = %v, want gap policy refusal before the database is used", err)
			}
		})
	}
}

func TestFreezeStartSnapshot_ValidatesFrozenGapPolicy(t *testing.T) {
	policy := &stage.GapPolicy{RegistrySHA256: "invalid"}
	for _, existing := range []bool{false, true} {
		if _, err := freezeStartSnapshot(stage.Snapshot{GapPolicy: policy}, nil, existing, func(stage.Snapshot) map[string]string { return map[string]string{} }); err == nil {
			t.Errorf("invalid frozen gap policy accepted for existing=%v", existing)
		}
	}
	if _, err := freezeStartSnapshot(stage.Snapshot{}, nil, false, func(stage.Snapshot) map[string]string { return map[string]string{} }); err != nil {
		t.Fatalf("historical absence rejected: %v", err)
	}
}

func TestValidateRel(t *testing.T) {
	for _, tc := range []struct {
		rel   string
		valid bool
	}{
		{"20261110", true},
		{"20261110_2", true},
		{"2026-11-10", false},
		{"20261110_100", false},
	} {
		if got := validateRel(tc.rel) == nil; got != tc.valid {
			t.Errorf("validateRel(%q) valid = %v, want %v", tc.rel, got, tc.valid)
		}
	}
}

func TestCompareRel(t *testing.T) {
	if CompareRel("20261110_10", "20261110_2") <= 0 {
		t.Fatal("sequence 10 must follow sequence 2")
	}
}

func TestSnapshot_Extend(t *testing.T) {
	original := stage.Snapshot{Stages: []string{"discover"}, Recipes: map[string]string{"discover": "one"}}
	updated, changed, err := extendSnapshot(original, []string{"discover", "fetch"}, map[string]string{"discover": "one", "fetch": "two"})
	if err != nil || !changed || len(updated.Stages) != 2 || updated.Recipes["fetch"] != "two" {
		t.Fatalf("extend = %+v, %v, %v", updated, changed, err)
	}
	if len(original.Stages) != 1 || len(original.Recipes) != 1 {
		t.Fatal("extension changed the frozen input")
	}
	if _, _, err = extendSnapshot(original, []string{"discover"}, map[string]string{"discover": "changed"}); err == nil {
		t.Fatal("changed frozen recipe accepted")
	}
}

func TestIncludedStages_StopsAtUntilAndPreservesEarlierStages(t *testing.T) {
	all := []string{"discover", "fetch", "relate", "build"}
	for _, tc := range []struct {
		until string
		prior int
		want  int
	}{
		{"fetch", 0, 2}, {"build", 2, 4}, {"fetch", 3, 3}, {"", 1, 4},
	} {
		got := includedStages(all, tc.until, tc.prior)
		if len(got) != tc.want {
			t.Errorf("until %q prior %d: got %v", tc.until, tc.prior, got)
		}
	}
}

func TestExtend_NeverInsertsExpandIntoFrozenRun(t *testing.T) {
	snapshot := stage.Snapshot{Stages: []string{"discover", "fetch"}, Recipes: map[string]string{"discover": "one", "fetch": "two"}}
	stages := []string{"discover", "expand", "fetch", "extract"}
	recipes := map[string]string{"discover": "one", "expand": "new", "fetch": "two", "extract": "three"}
	got, changed, err := extendSnapshot(snapshot, stages, recipes)
	if err != nil || !changed || !reflect.DeepEqual(got.Stages, []string{"discover", "fetch", "extract"}) {
		t.Fatalf("stages=%v changed=%v err=%v", got.Stages, changed, err)
	}
}

func TestExtend_LegacyDiscoverOmitsExpand(t *testing.T) {
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":0}}`), Stages: []string{"discover"}, Recipes: map[string]string{"discover": "one"}}
	got, _, err := extendSnapshot(snapshot, []string{"discover", "expand", "fetch"}, map[string]string{"discover": "one", "expand": "two", "fetch": "three"})
	if err != nil || !reflect.DeepEqual(got.Stages, []string{"discover", "fetch"}) {
		t.Fatalf("stages=%v err=%v", got.Stages, err)
	}
}

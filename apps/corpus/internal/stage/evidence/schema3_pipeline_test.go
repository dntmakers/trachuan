package evidence

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func TestSchema3PrivatePipelineRejectsInvalidAuthorityEarly(t *testing.T) {
	s := New(Config{})
	run := stage.Run{Country: "vn", Rel: testRel, Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}}}
	for _, tc := range []struct {
		name string
		item stage.Item
		want string
	}{
		{"identity", stage.Item{Key: "wrong"}, "evidence item identity mismatch"},
		{"proof", stage.Item{Key: itemKey(run)}, "opted-in snapshot requires predecessor_proof, previous report and locked predecessor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.processSchema3(context.Background(), stage.Env{}, run, tc.item)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("process: %v", err)
			}
			_, err = s.resolveSchema3(context.Background(), stage.Env{}, run, tc.item, artifact.Result{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("resolve: %v", err)
			}
		})
	}
}

func TestSchema3InputHashBindsFrozenAuthorities(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, false)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	original, err := schema3InputHash(authorities, &previous)
	if err != nil {
		t.Fatal(err)
	}
	cases := []func(*schema3Authorities){
		func(a *schema3Authorities) { a.Inventory = []byte("changed") },
		func(a *schema3Authorities) { a.Bindings.ReportSHA256 = "changed" },
		func(a *schema3Authorities) { a.Build.SHA256 = "changed" },
		func(a *schema3Authorities) { a.Profile.KnowledgeSHA256 = "changed" },
		func(a *schema3Authorities) { a.Profile.KnowledgeReportSHA256 = "changed" },
	}
	for _, change := range cases {
		next := authorities
		change(&next)
		got, hashErr := schema3InputHash(next, &previous)
		if hashErr == nil && got == original {
			t.Fatal("authority change did not change input hash")
		}
	}
	if _, err = schema3InputHash(authorities, &releasechange.VerifiedPredecessor{}); err == nil {
		t.Fatal("unverified predecessor accepted")
	}
}

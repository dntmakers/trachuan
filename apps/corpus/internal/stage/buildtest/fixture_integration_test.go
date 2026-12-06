//go:build integration

package buildtest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestCleanup_MarkedAndAbsentDatabases(t *testing.T) {
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	admin, err := pgx.Connect(ctx, builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	var temp, final string
	if !t.Run("fixture", func(t *testing.T) {
		f := New(t, nil)
		temp = "corpus_tmp_vn_" + f.Item.InputHash[:24]
		final = "corpus_vn_" + f.Run.Rel
		if cleanupErr := cleanupFixtureDatabase(ctx, admin, temp, "vn/"+f.Run.Rel); cleanupErr != nil {
			t.Fatal(cleanupErr)
		}
		date, _, _ := strings.Cut(f.Run.Rel, "_")
		if cleanupErr := cleanupFixtureDatabase(ctx, admin, final, "vn/"+date); cleanupErr == nil {
			t.Fatal("database with a different ownership marker accepted")
		}
	}) {
		t.Fatal("fixture subtest failed")
	}
	for _, name := range []string{temp, final} {
		var exists bool
		if err = admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil || exists {
			t.Fatalf("database %s exists=%v error=%v", name, exists, err)
		}
	}
}

func TestNew_FrozenCentralIssuers(t *testing.T) {
	f := New(t, nil)
	list, err := source.Parse(f.Run.Snapshot.SourceList)
	if err != nil || len(list.CentralIssuers) == 0 {
		t.Fatalf("missing central issuers: %v", err)
	}
	var raw []byte
	if err = f.Env.DB.QueryRow(context.Background(), `SELECT snapshot FROM run WHERE id=$1`, f.Run.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var stored stage.Snapshot
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	storedList, err := source.Parse(stored.SourceList)
	if err != nil || storedList.CentralIssuers["SYN"] != "SYNTHETIC ISSUER" {
		t.Fatalf("stored issuer table invalid: %v", err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(f.Run.Snapshot.SourceList))
	if stored.SourceListHash != hash {
		t.Fatal("stored source hash differs from frozen input")
	}
}

func TestNew_ExtractGapHasEvidence(t *testing.T) {
	f := New(t, nil)
	inv, err := build.LoadInventory(context.Background(), store.New(f.Env.DB), f.Run, "embed")
	if err != nil {
		t.Fatal(err)
	}
	for _, gap := range inv.Gaps {
		if gap.Stage == "extract" && gap.ItemKey == "vn:vbpl:1" && gap.Kind == "no_text_source" {
			return
		}
	}
	t.Fatal("missing extract gap evidence")
}

func TestNew_CommittedBuildCanBeVerified(t *testing.T) {
	f := New(t, nil)
	resolved, err := filepath.EvalSymlinks(f.Env.Artifacts.Root)
	if err != nil || resolved != f.Env.Artifacts.Root {
		t.Fatalf("artifact root %q resolved %q err %v", f.Env.Artifacts.Root, resolved, err)
	}
	if _, err = f.EvalConfig.Suite.PinnedWarningCases("vn"); err != nil {
		t.Fatal(err)
	}
	if _, err = f.EvalConfig.Suite.PinnedValidityCases(); err != nil {
		t.Fatal(err)
	}
	got, err := build.VerifyForRun(context.Background(), f.Config, store.New(f.Env.DB), f.Env.Artifacts, f.Run)
	if err != nil || got.SHA256 != f.Artifact.SHA256 {
		t.Fatalf("artifact %+v error %v", got, err)
	}
}

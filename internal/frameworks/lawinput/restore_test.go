package lawinput

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/retrieval"
)

func syntheticVerifiedInMemory(t *testing.T) *Verified {
	t.Helper()
	base := t.TempDir()
	payload := []byte("dump")
	dumpPath := filepath.Join(base, "corpus.dump")
	if err := os.WriteFile(dumpPath, payload, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dumpPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	sum := sha256.Sum256(payload)
	return &Verified{
		verified: true,
		release: ReleaseEntry{
			Country:        "vn",
			Rel:            "20990101",
			Sequence:       1,
			ManifestSHA256: strings.Repeat("a", 64),
			DumpSHA256:     hex.EncodeToString(sum[:]),
			DumpSize:       int64(len(payload)),
			SchemaVersion:  9,
		},
		manifestBytes: []byte(`{}`),
		bundleBytes:   []byte(`{}`),
		dumpObject:    "vn/20990101/corpus.dump",
		extensions:    map[string]string{"vector": "0.8.0", "ltree": "1.3"},
		recipes: lawreview.Recipes{
			Dense:     json.RawMessage(`{"version":1}`),
			Chunk:     json.RawMessage(`{"version":1}`),
			Lexical:   json.RawMessage(`{"version":1}`),
			Retrieval: json.RawMessage(`{"version":1}`),
		},
		dumpFile: f,
	}
}

func TestRestore_RefusesUnverifiedOrClosed(t *testing.T) {
	ctx := context.Background()

	valid := syntheticVerifiedInMemory(t)
	if _, err := Restore(ctx, valid, nil, RestoreConfig{}); err != nil {
		t.Fatalf("accepted control failed: %v", err)
	}

	if _, err := Restore(ctx, nil, nil, RestoreConfig{}); !errors.Is(err, errUnverifiedRelease) {
		t.Fatalf("nil Verified: got %v, want %v", err, errUnverifiedRelease)
	}
	if _, err := Restore(ctx, &Verified{}, nil, RestoreConfig{}); !errors.Is(err, errUnverifiedRelease) {
		t.Fatalf("zero Verified: got %v, want %v", err, errUnverifiedRelease)
	}
	unconstructed := syntheticVerifiedInMemory(t)
	unconstructed.verified = false
	if _, err := Restore(ctx, unconstructed, nil, RestoreConfig{}); !errors.Is(err, errUnverifiedRelease) {
		t.Fatalf("unverified struct: got %v, want %v", err, errUnverifiedRelease)
	}
	noFile := syntheticVerifiedInMemory(t)
	_ = noFile.dumpFile.Close()
	noFile.dumpFile = nil
	if _, err := Restore(ctx, noFile, nil, RestoreConfig{}); !errors.Is(err, errUnverifiedRelease) {
		t.Fatalf("Verified without dumpFile: got %v, want %v", err, errUnverifiedRelease)
	}
	closed := syntheticVerifiedInMemory(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, closed, nil, RestoreConfig{}); !errors.Is(err, errUnverifiedRelease) {
		t.Fatalf("closed Verified: got %v, want %v", err, errUnverifiedRelease)
	}
}

func TestRestore_RefusesInvalidTempDir(t *testing.T) {
	ctx := context.Background()
	v := syntheticVerifiedInMemory(t)
	target := []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(base, "real")
	if err = os.Mkdir(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "link")
	if err = os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	regularFile := filepath.Join(base, "file")
	if err = os.WriteFile(regularFile, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	baseCfg := RestoreConfig{
		BuilderURL: "postgres://builder:secret@192.0.2.1:5432/postgres?sslmode=disable",
		Template:   "corpus_template",
		PgRestore:  "pg_restore",
	}

	for _, tc := range []struct {
		name string
		dir  string
	}{
		{"empty", ""},
		{"relative", "work/tmp"},
		{"unclean", realDir + "/../real"},
		{"missing", filepath.Join(base, "missing")},
		{"file", regularFile},
		{"symlink", linkDir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg
			cfg.TempDir = tc.dir
			if _, restoreErr := Restore(ctx, v, target, cfg); !errors.Is(restoreErr, errInvalidTempDir) {
				t.Fatalf("TempDir %q: got %v, want %v", tc.dir, restoreErr, errInvalidTempDir)
			}
		})
	}

	t.Run("valid-control-passes-tempdir-guard", func(t *testing.T) {
		if checkErr := checkNoSymlinkDirectory(realDir); checkErr != nil {
			t.Fatalf("checkNoSymlinkDirectory(realDir): %v", checkErr)
		}
		cfg := baseCfg
		cfg.TempDir = realDir
		_, restoreErr := Restore(ctx, v, target, cfg)
		if restoreErr == nil || errors.Is(restoreErr, errInvalidTempDir) || !strings.Contains(restoreErr.Error(), "local endpoint") {
			t.Fatalf("expected valid TempDir to pass guard and fail on remote builder endpoint, got %v", restoreErr)
		}
	})
}

func TestBuildProjection_ErrorsExcludeLawText(t *testing.T) {
	const secretLawText = "PROVISION_TEXT_MUST_NEVER_APPEAR_IN_ERRORS"
	missingParent := int64(999)
	docs := map[string]lawreview.Document{
		"vn:vbpl:1": {
			Present:      true,
			NumberNorm:   "01/2099",
			TextSource:   "source_tree",
			TextComplete: true,
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
			Nodes: []retrieval.Provision{
				{ID: 1, ParentID: &missingParent, Identity: retrieval.Identity{Country: "vn", DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}, Text: secretLawText},
			},
			Projections: map[string]lawreview.Projection{
				"dieu-5": {Text: secretLawText},
			},
		},
	}
	_, err := buildProjection([]Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, docs)
	if err == nil {
		t.Fatal("expected broken ancestry error")
	}
	if strings.Contains(err.Error(), secretLawText) {
		t.Fatalf("error leaked law text: %v", err)
	}

	docs["vn:vbpl:1"] = lawreview.Document{
		Present:      true,
		NumberNorm:   "01/2099",
		TextSource:   "source_tree",
		TextComplete: true,
		StatusClass:  "in_force",
		StatusBasis:  "source_status",
		IsCurrent:    true,
		Nodes: []retrieval.Provision{
			{ID: 1, Identity: retrieval.Identity{Country: "vn", DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}, Text: secretLawText},
		},
	}
	_, err = buildProjection([]Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, docs)
	if err == nil {
		t.Fatal("expected missing frozen own-text projection error")
	}
	if strings.Contains(err.Error(), secretLawText) {
		t.Fatalf("error leaked law text: %v", err)
	}
}

func TestRestore_RefusesMissingPgRestoreWithoutDefaultingToPATH(t *testing.T) {
	ctx := context.Background()
	v := syntheticVerifiedInMemory(t)
	target := []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := NewRestoreConfig("postgres://192.0.2.1/postgres", "", "", dir)
	if cfg.PgRestore != "" {
		t.Fatalf("NewRestoreConfig defaulted PgRestore to %q", cfg.PgRestore)
	}
	if _, err = Restore(ctx, v, target, cfg); !errors.Is(err, errMissingPgRestore) {
		t.Fatalf("Restore without pg_restore: got %v, want %v", err, errMissingPgRestore)
	}
}

func TestRestore_CarriesConfigErrorOnlyWhenATargetNeedsTheTool(t *testing.T) {
	ctx := context.Background()
	v := syntheticVerifiedInMemory(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("resolve executable pg_restore: not found")
	cfg := NewRestoreConfig("postgres://192.0.2.1/postgres", "", "", dir)
	cfg.ConfigErr = cause
	if _, err = Restore(ctx, v, nil, cfg); err != nil {
		t.Fatalf("Restore without targets needed the tool: %v", err)
	}
	target := []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}
	if _, err = Restore(ctx, syntheticVerifiedInMemory(t), target, cfg); !errors.Is(err, cause) {
		t.Fatalf("Restore with a target: got %v, want %v", err, cause)
	}
}

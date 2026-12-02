package lawinput

import (
	"context"
	"encoding/json"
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
	dumpPath := filepath.Join(base, "corpus.dump")
	if err := os.WriteFile(dumpPath, []byte("dump"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dumpPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return &Verified{
		verified: true,
		release: ReleaseEntry{
			Country:        "vn",
			Rel:            "20990101",
			Sequence:       1,
			ManifestSHA256: strings.Repeat("a", 64),
			DumpSHA256:     strings.Repeat("b", 64),
			DumpSize:       4,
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
	target := []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}
	cfg := RestoreConfig{TempDir: t.TempDir()}

	if _, err := Restore(ctx, nil, target, cfg); err == nil {
		t.Fatal("accepted nil Verified")
	}
	if _, err := Restore(ctx, &Verified{}, target, cfg); err == nil {
		t.Fatal("accepted zero Verified")
	}
	unconstructed := syntheticVerifiedInMemory(t)
	unconstructed.verified = false
	if _, err := Restore(ctx, unconstructed, target, cfg); err == nil {
		t.Fatal("accepted unverified struct")
	}
	noFile := syntheticVerifiedInMemory(t)
	_ = noFile.dumpFile.Close()
	noFile.dumpFile = nil
	if _, err := Restore(ctx, noFile, target, cfg); err == nil {
		t.Fatal("accepted Verified without open dumpFile")
	}
	closed := syntheticVerifiedInMemory(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, closed, target, cfg); err == nil {
		t.Fatal("accepted closed Verified")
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

	for _, tc := range []struct {
		name string
		dir  string
	}{
		{"empty", ""},
		{"relative", "work/tmp"},
		{"missing", filepath.Join(base, "missing")},
		{"symlink", linkDir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, restoreErr := Restore(ctx, v, target, RestoreConfig{TempDir: tc.dir}); restoreErr == nil {
				t.Fatalf("accepted invalid TempDir %q", tc.dir)
			}
		})
	}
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

//go:build darwin

package releasefetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestFetch_StopsOnCancelledContext(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	if err = os.WriteFile(source, []byte("dump"), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("dump"))
	digest := hex.EncodeToString(sum[:])
	ops := operations{refresh: func(context.Context) error { return nil }, artifact: func(context.Context, string, string) ([]byte, []byte, error) { return []byte("m"), []byte("b"), nil }, verify: func(context.Context, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return &releaseverify.Result{Manifest: releaseverify.Manifest{"dump": map[string]any{"object": "vn/20990101/corpus.dump", "size": json.Number("4"), "sha256": digest}}, ManifestBytes: []byte("m"), BundleBytes: []byte("b")}, nil
	}, space: func(*os.File, int64) error { return nil }}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	target := filepath.Join(root, "result")
	if err = fetch(ctx, Request{Country: "vn", Release: "20990101", Out: target, LocalDump: source}, ops); err == nil {
		t.Fatal("accepted cancelled fetch")
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("published cancelled fetch")
	}
}

func TestFetch_LocalDumpUsesVerifiedBytes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	if err = os.WriteFile(source, []byte("dump"), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("dump"))
	digest := hex.EncodeToString(sum[:])
	ops := operations{refresh: func(context.Context) error { return nil }, artifact: func(context.Context, string, string) ([]byte, []byte, error) {
		return []byte("manifest"), []byte("bundle"), nil
	}, verify: func(context.Context, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return &releaseverify.Result{Manifest: releaseverify.Manifest{"dump": map[string]any{"object": "vn/20990101/corpus.dump", "size": json.Number("4"), "sha256": digest}}, ManifestBytes: []byte("manifest"), BundleBytes: []byte("bundle")}, nil
	}, download: func(context.Context, dumpMetadata, io.Writer, *staging) error {
		t.Fatal("unexpected download")
		return nil
	}, space: func(*os.File, int64) error { return nil }}
	out := filepath.Join(root, "result")
	if err = fetch(context.Background(), Request{Country: "vn", Release: "20990101", Out: out, LocalDump: source}, ops); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "corpus.dump"))
	if err != nil || string(got) != "dump" {
		t.Fatal("local dump mismatch")
	}
}

func TestFetch_RefusesChangedDownloadAndRemovesStaging(t *testing.T) {
	for _, body := range []string{"evil", "dum", "dumps"} {
		t.Run(body, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256([]byte("dump"))
			digest := hex.EncodeToString(sum[:])
			ops := operations{refresh: func(context.Context) error { return nil }, artifact: func(context.Context, string, string) ([]byte, []byte, error) {
				return []byte("manifest"), []byte("bundle"), nil
			}, verify: func(context.Context, string, string, []byte, []byte) (*releaseverify.Result, error) {
				return &releaseverify.Result{Manifest: releaseverify.Manifest{"dump": map[string]any{"object": "vn/20990101/corpus.dump", "size": json.Number("4"), "sha256": digest}}, ManifestBytes: []byte("manifest"), BundleBytes: []byte("bundle")}, nil
			}, download: func(_ context.Context, _ dumpMetadata, out io.Writer, _ *staging) error {
				_, writeErr := io.WriteString(out, body)
				return writeErr
			}, space: func(*os.File, int64) error { return nil }}
			if err = fetch(context.Background(), Request{Country: "vn", Release: "20990101", Out: filepath.Join(root, "result")}, ops); err == nil {
				t.Fatal("accepted changed dump")
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 0 {
				t.Fatal("partial output left behind")
			}
		})
	}
}

func TestFetch_RequiresVerifiedManifestBeforeDump(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	called := false
	ops := operations{refresh: func(context.Context) error { return nil }, artifact: func(context.Context, string, string) ([]byte, []byte, error) {
		return []byte("manifest"), []byte("bundle"), nil
	}, verify: func(context.Context, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return nil, errors.New("bad signature")
	}, download: func(context.Context, dumpMetadata, io.Writer, *staging) error { called = true; return nil }, space: func(*os.File, int64) error { return nil }}
	err = fetch(context.Background(), Request{Country: "vn", Release: "20990101", Out: filepath.Join(root, "result")}, ops)
	if err == nil || called {
		t.Fatal("unverified manifest reached dump")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("partial output left behind")
	}
}
func TestFetch_PublishesOnlyVerifiedBytes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("dump"))
	digest := hex.EncodeToString(sum[:])
	ops := operations{refresh: func(context.Context) error { return nil }, artifact: func(context.Context, string, string) ([]byte, []byte, error) {
		return []byte("manifest"), []byte("bundle"), nil
	}, verify: func(context.Context, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return &releaseverify.Result{Manifest: releaseverify.Manifest{"dump": map[string]any{"object": "vn/20990101/corpus.dump", "size": json.Number("4"), "sha256": digest}}, ManifestBytes: []byte("verified manifest"), BundleBytes: []byte("verified bundle")}, nil
	}, download: func(_ context.Context, _ dumpMetadata, out io.Writer, _ *staging) error {
		_, writeErr := io.WriteString(out, "dump")
		return writeErr
	}, space: func(*os.File, int64) error { return nil }}
	out := filepath.Join(root, "result")
	if err = fetch(context.Background(), Request{Country: "vn", Release: "20990101", Out: out}, ops); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"manifest.json": "verified manifest", "manifest.sigstore.json": "verified bundle", "corpus.dump": "dump"} {
		got, readErr := os.ReadFile(filepath.Join(out, name))
		if readErr != nil || string(got) != want {
			t.Fatalf("bad output %s: %v", name, readErr)
		}
	}
	if err = fetch(context.Background(), Request{Country: "vn", Release: "20990101", Out: out}, ops); err == nil {
		t.Fatal("overwrote existing output")
	}
}

package lawinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func requireOCRFS(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
}

func syntheticManifest(rel string, schemaVersion int, dump []byte) (releaseverify.Manifest, []byte, string) {
	sum := sha256.Sum256(dump)
	digest := hex.EncodeToString(sum[:])
	m := releaseverify.Manifest{
		"country":        "vn",
		"rel":            rel,
		"sequence":       json.Number("7"),
		"schema_version": json.Number(string(rune('0' + schemaVersion))),
		"dump": map[string]any{
			"object": "vn/" + rel + "/corpus.dump",
			"sha256": digest,
			"size":   json.Number(jsonNumber(len(dump))),
		},
		"extensions": map[string]any{
			"vector": "0.8.0",
			"ltree":  "1.3",
		},
		"recipes": map[string]any{
			"dense":     map[string]any{"version": json.Number("1"), "query_hash": strings.Repeat("a", 64)},
			"chunk":     map[string]any{"version": json.Number("1")},
			"lexical":   map[string]any{"version": json.Number("1")},
			"retrieval": map[string]any{"version": json.Number("1")},
		},
	}
	raw, _ := json.Marshal(m)
	mSum := sha256.Sum256(raw)
	return m, raw, hex.EncodeToString(mSum[:])
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func writePreparedDir(t *testing.T, manifest, bundle, dump []byte) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "prepared")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		"manifest.json":          manifest,
		"manifest.sigstore.json": bundle,
		"corpus.dump":            dump,
	} {
		if err = os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func stubVerifier(m releaseverify.Manifest, wantCountry, wantRel string, wantManifest, wantBundle []byte, sha string) verifierFunc {
	return func(_ context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error) {
		if kind != releaseverify.Law || country != wantCountry || rel != wantRel {
			return nil, errors.New("identity mismatch")
		}
		if !bytes.Equal(manifest, wantManifest) || !bytes.Equal(bundle, wantBundle) {
			return nil, errors.New("buffer mismatch")
		}
		return &releaseverify.Result{
			Manifest:      m,
			ManifestBytes: bytes.Clone(manifest),
			BundleBytes:   bytes.Clone(bundle),
			SHA256:        sha,
		}, nil
	}
}

func openTempDump(t *testing.T, content []byte) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "corpus.dump")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestVerifyWith_InputGuardsCrossPlatform(t *testing.T) {
	noop := func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return nil, errors.New("unexpected verifier call")
	}
	if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: "relative/dir"}, noop); err == nil {
		t.Fatal("accepted relative directory")
	}
	if _, err := verifyWith(context.Background(), Selection{Country: "us", Rel: "20990101", Dir: "/tmp/dir"}, noop); err == nil {
		t.Fatal("accepted unsupported country")
	}
	if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: "/tmp/dir"}, nil); err == nil {
		t.Fatal("accepted nil verifier")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := verifyWith(ctx, Selection{Country: "vn", Rel: "20990101", Dir: "/tmp/dir"}, noop); err == nil {
		t.Fatal("accepted cancelled context")
	}
}

func TestVerifyOpened_ValidAndBufferBinding(t *testing.T) {
	dump := []byte("synthetic-custom-dump-bytes")
	m, mBytes, mSHA := syntheticManifest("20990101", 9, dump)
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	dumpFile := openTempDump(t, dump)

	verified, err := verifyOpened(context.Background(), "vn", "20990101", mBytes, bundle, dumpFile, stubVerifier(m, "vn", "20990101", mBytes, bundle, mSHA))
	if err != nil {
		t.Fatalf("verifyOpened: %v", err)
	}
	defer func() { _ = verified.Close() }()

	rel := verified.Release()
	if rel.Country != "vn" || rel.Rel != "20990101" || rel.Sequence != 7 || rel.SchemaVersion != 9 || rel.ManifestSHA256 != mSHA || rel.DumpSize != int64(len(dump)) {
		t.Fatalf("unexpected release entry: %+v", rel)
	}
	gotManifest := verified.ManifestBytes()
	gotBundle := verified.BundleBytes()
	if !bytes.Equal(gotManifest, mBytes) || !bytes.Equal(gotBundle, bundle) {
		t.Fatal("verified buffers mismatch")
	}
	gotManifest[0] ^= 0xff
	gotBundle[0] ^= 0xff
	if !bytes.Equal(verified.ManifestBytes(), mBytes) || !bytes.Equal(verified.BundleBytes(), bundle) {
		t.Fatal("mutating returned buffers affected verified state")
	}
}

func TestVerifyOpened_RefusesSchema8AfterSignatureCheck(t *testing.T) {
	dump := []byte("schema-8-dump")
	m, mBytes, mSHA := syntheticManifest("20990101", 8, dump)
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	dumpFile := openTempDump(t, dump)

	called := false
	inner := stubVerifier(m, "vn", "20990101", mBytes, bundle, mSHA)
	verify := func(ctx context.Context, kind releaseverify.Kind, country, rel string, manifest, b []byte) (*releaseverify.Result, error) {
		called = true
		return inner(ctx, kind, country, rel, manifest, b)
	}
	verified, err := verifyOpened(context.Background(), "vn", "20990101", mBytes, bundle, dumpFile, verify)
	if !called {
		t.Fatal("signature verifier was not called before schema check")
	}
	if err == nil || !strings.Contains(err.Error(), "schema version 8") || verified != nil {
		t.Fatalf("expected schema 8 refusal, got verified=%v err=%v", verified, err)
	}
}

func TestVerifyWith_DirectoryRules(t *testing.T) {
	requireOCRFS(t)
	dump := []byte("dump-bytes")
	m, mBytes, mSHA := syntheticManifest("20990101", 9, dump)
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	verify := stubVerifier(m, "vn", "20990101", mBytes, bundle, mSHA)

	t.Run("valid-and-buffer-preserved-after-disk-swap", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		verified, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify)
		if err != nil {
			t.Fatalf("verifyWith: %v", err)
		}
		defer func() { _ = verified.Close() }()
		if err = os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("swapped"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "manifest.sigstore.json"), []byte("swapped"), 0600); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(verified.ManifestBytes(), mBytes) || !bytes.Equal(verified.BundleBytes(), bundle) {
			t.Fatal("verified buffers were not preserved after disk swap")
		}
	})

	t.Run("sticky-dir-user-owned", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		if err := os.Chmod(dir, 0700|os.ModeSticky); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil || !strings.Contains(err.Error(), "unsafe law input directory") {
			t.Fatalf("user-owned sticky directory: %v", err)
		}
	})

	t.Run("sticky-dir-world-writable", func(t *testing.T) {
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: "/private/tmp"}, verify); err == nil || !strings.Contains(err.Error(), "must not be sticky or world-writable") {
			t.Fatalf("root-owned sticky world-writable directory: %v", err)
		}
	})

	t.Run("empty-manifest", func(t *testing.T) {
		dir := writePreparedDir(t, nil, bundle, dump)
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted empty manifest")
		}
	})

	t.Run("oversized-manifest", func(t *testing.T) {
		dir := writePreparedDir(t, bytes.Repeat([]byte("a"), int(MaxManifestBytes)+1), bundle, dump)
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted oversized manifest")
		}
	})

	t.Run("oversized-bundle", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bytes.Repeat([]byte("b"), int(MaxBundleBytes)+1), dump)
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted oversized bundle")
		}
	})

	t.Run("missing-file", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		if err := os.Remove(filepath.Join(dir, "corpus.dump")); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted missing corpus.dump")
		}
	})

	t.Run("extra-file", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted extra file")
		}
	})

	t.Run("symlink-dir", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		link := filepath.Join(filepath.Dir(dir), "link-dir")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: link}, verify); err == nil {
			t.Fatal("accepted symlink directory")
		}
	})

	t.Run("symlink-file", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		realDump := filepath.Join(filepath.Dir(dir), "real.dump")
		if err := os.WriteFile(realDump, dump, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(dir, "corpus.dump")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realDump, filepath.Join(dir, "corpus.dump")); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted symlink file")
		}
	})

	t.Run("subdirectory-entry", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		if err := os.Remove(filepath.Join(dir, "corpus.dump")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "corpus.dump"), 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted directory as corpus.dump")
		}
	})

	t.Run("fifo-entry", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		fifo := filepath.Join(dir, "corpus.dump")
		if err := os.Remove(fifo); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mkfifo(fifo, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted fifo as corpus.dump")
		}
	})

	t.Run("dump-hash-mismatch", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, []byte("wrong-byte"))
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted mismatched dump hash")
		}
	})

	t.Run("dump-size-mismatch", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, append(bytes.Clone(dump), 'x'))
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, verify); err == nil {
			t.Fatal("accepted mismatched dump size")
		}
	})

	t.Run("verifier-error", func(t *testing.T) {
		dir := writePreparedDir(t, mBytes, bundle, dump)
		fail := func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			return nil, errors.New("signature refused")
		}
		if _, err := verifyWith(context.Background(), Selection{Country: "vn", Rel: "20990101", Dir: dir}, fail); err == nil {
			t.Fatal("accepted verifier failure")
		}
	})
}

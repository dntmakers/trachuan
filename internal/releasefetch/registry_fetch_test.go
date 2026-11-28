package releasefetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestRegistry_ResolvesOnceAndBindsLayers(t *testing.T) {
	manifest := []byte("manifest")
	bundle := []byte("bundle")
	mh := sha256.Sum256(manifest)
	bh := sha256.Sum256(bundle)
	artifact, _ := json.Marshal(map[string]any{"artifactType": "application/vnd.trachuan.corpus-release.v1", "layers": []any{map[string]any{"digest": "sha256:" + hex.EncodeToString(mh[:]), "size": len(manifest), "annotations": map[string]string{"org.opencontainers.image.title": "manifest.json"}}, map[string]any{"digest": "sha256:" + hex.EncodeToString(bh[:]), "size": len(bundle), "annotations": map[string]string{"org.opencontainers.image.title": "manifest.sigstore.json"}}}})
	root := sha256.Sum256(artifact)
	rootDigest := "sha256:" + hex.EncodeToString(root[:])
	var calls [][]string
	tamper := false
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		calls = append(calls, append([]string(nil), args...))
		switch args[0] {
		case "version":
			_, _ = io.WriteString(out, "Version: 1.3.6\n")
		case "resolve":
			_, _ = io.WriteString(out, rootDigest+"\n")
		case "manifest":
			_, _ = out.Write(artifact)
		case "blob":
			if tamper {
				_, _ = out.Write(bytes.Repeat([]byte("x"), len(manifest)))
			} else if strings.HasSuffix(args[len(args)-1], hex.EncodeToString(mh[:])) {
				_, _ = out.Write(manifest)
			} else {
				_, _ = out.Write(bundle)
			}
		}
		return nil
	}
	c := registry{oras: transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}, repository: "ghcr.io/example/release"}
	m, b, err := c.fetch(context.Background(), "vn-20990101")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m, manifest) || !bytes.Equal(b, bundle) {
		t.Fatal("wrong payload")
	}
	n := 0
	for _, args := range calls {
		if args[0] == "resolve" {
			n++
		}
		if args[0] == "manifest" && args[len(args)-1] != "ghcr.io/example/release@"+rootDigest {
			t.Fatal("manifest not fetched by digest")
		}
	}
	if n != 1 {
		t.Fatalf("resolved %d times", n)
	}
	tamper = true
	if _, _, err = c.fetch(context.Background(), "vn-20990101"); err == nil {
		t.Fatal("accepted substituted transport bytes")
	}
}

package releasefetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func imageArtifactJSON(layers map[string]int, artifactType string) string {
	hash := strings.Repeat("a", 64)
	parts := []string{}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "host-bundle.tar.gz", "extra.json"} {
		if size, ok := layers[name]; ok {
			parts = append(parts, fmt.Sprintf(`{"digest":"sha256:%s","size":%d,"annotations":{"org.opencontainers.image.title":"%s"}}`, hash, size, name))
		}
	}
	return `{"artifactType":"` + artifactType + `","layers":[` + strings.Join(parts, ",") + `]}`
}

func TestImageArtifact_RequiresThreeBoundedLayers(t *testing.T) {
	release := "application/vnd.trachuan.release.v1"
	full := map[string]int{"manifest.json": 1, "manifest.sigstore.json": 2, "host-bundle.tar.gz": 3}
	with := func(name string, size int) map[string]int {
		out := map[string]int{}
		for k, v := range full {
			out[k] = v
		}
		if size < 0 {
			delete(out, name)
		} else {
			out[name] = size
		}
		return out
	}
	cases := []struct {
		name, data string
		accept     bool
	}{
		{"valid", imageArtifactJSON(full, release), true},
		{"layer limits", imageArtifactJSON(map[string]int{"manifest.json": 1024 * 1024, "manifest.sigstore.json": 2 * 1024 * 1024, "host-bundle.tar.gz": 16 * 1024 * 1024}, release), true},
		{"corpus type", imageArtifactJSON(full, "application/vnd.trachuan.corpus-release.v1"), false},
		{"missing host bundle", imageArtifactJSON(with("host-bundle.tar.gz", -1), release), false},
		{"missing manifest", imageArtifactJSON(with("manifest.json", -1), release), false},
		{"extra layer", imageArtifactJSON(with("extra.json", 1), release), false},
		{"oversize host bundle", imageArtifactJSON(with("host-bundle.tar.gz", 16*1024*1024+1), release), false},
		{"oversize manifest", imageArtifactJSON(with("manifest.json", 1024*1024+1), release), false},
		{"oversize signature", imageArtifactJSON(with("manifest.sigstore.json", 2*1024*1024+1), release), false},
		{"empty host bundle", imageArtifactJSON(with("host-bundle.tar.gz", 0), release), false},
		{"duplicate title", strings.Replace(imageArtifactJSON(full, release), "host-bundle.tar.gz", "manifest.json", 1), false},
		{"trailing data", imageArtifactJSON(full, release) + "{}", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layers, err := parseArtifactKind([]byte(tc.data), imageArtifact)
			if (err == nil) != tc.accept || (tc.accept && len(layers) != 3) {
				t.Fatalf("accept=%t error=%v", err == nil, err)
			}
		})
	}
	if _, err := parseArtifact([]byte(imageArtifactJSON(full, release))); err == nil {
		t.Fatal("corpus fetch accepted an image artifact")
	}
}

func TestRegistry_ImageResolvesOnceAndBindsThreeLayers(t *testing.T) {
	payloads := map[string][]byte{"manifest.json": []byte("manifest"), "manifest.sigstore.json": []byte("bundle"), "host-bundle.tar.gz": []byte("host bundle")}
	digests := map[string]string{}
	var layers []any
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "host-bundle.tar.gz"} {
		sum := sha256.Sum256(payloads[name])
		digests[name] = hex.EncodeToString(sum[:])
		layers = append(layers, map[string]any{"digest": "sha256:" + digests[name], "size": len(payloads[name]), "annotations": map[string]string{"org.opencontainers.image.title": name}})
	}
	artifact, err := json.Marshal(map[string]any{"artifactType": "application/vnd.trachuan.release.v1", "layers": layers})
	if err != nil {
		t.Fatal(err)
	}
	root := sha256.Sum256(artifact)
	rootDigest := "sha256:" + hex.EncodeToString(root[:])
	var calls [][]string
	tamper := ""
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
			for name, digest := range digests {
				if strings.HasSuffix(args[len(args)-1], digest) {
					data := payloads[name]
					if name == tamper {
						data = bytes.Repeat([]byte("x"), len(data))
					}
					_, _ = out.Write(data)
				}
			}
		}
		return nil
	}
	c := registry{oras: transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}, repository: "ghcr.io/example/trachuan-release"}
	m, b, h, err := c.fetchImage(context.Background(), "v0.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m, payloads["manifest.json"]) || !bytes.Equal(b, payloads["manifest.sigstore.json"]) || !bytes.Equal(h, payloads["host-bundle.tar.gz"]) {
		t.Fatal("wrong payload")
	}
	resolved := 0
	for _, args := range calls {
		if args[0] == "resolve" {
			resolved++
			if args[1] != "ghcr.io/example/trachuan-release:v0.1.1" {
				t.Fatalf("resolved %q", args[1])
			}
		}
		if (args[0] == "manifest" || args[0] == "blob") && !strings.HasPrefix(args[len(args)-1], "ghcr.io/example/trachuan-release@sha256:") {
			t.Fatalf("fetched %q not by digest", args[len(args)-1])
		}
	}
	if resolved != 1 {
		t.Fatalf("resolved %d times", resolved)
	}
	for name := range payloads {
		tamper = name
		if _, _, _, err = c.fetchImage(context.Background(), "v0.1.1"); err == nil {
			t.Fatalf("accepted substituted %s", name)
		}
	}
}

func TestRegistry_ImageLayersAreBoundedWhileStreaming(t *testing.T) {
	payload := []byte("host bundle")
	sum := sha256.Sum256(payload)
	layer := func(name string, size int) map[string]any {
		return map[string]any{"digest": "sha256:" + hex.EncodeToString(sum[:]), "size": size, "annotations": map[string]string{"org.opencontainers.image.title": name}}
	}
	artifact, err := json.Marshal(map[string]any{"artifactType": "application/vnd.trachuan.release.v1", "layers": []any{layer("manifest.json", len(payload)), layer("manifest.sigstore.json", len(payload)), layer("host-bundle.tar.gz", len(payload))}})
	if err != nil {
		t.Fatal(err)
	}
	root := sha256.Sum256(artifact)
	accepted := 0
	var refused error
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		switch args[0] {
		case "version":
			_, _ = io.WriteString(out, "Version: 1.3.6\n")
		case "resolve":
			_, _ = io.WriteString(out, "sha256:"+hex.EncodeToString(root[:])+"\n")
		case "manifest":
			_, _ = out.Write(artifact)
		case "blob":
			for range 3 {
				n, writeErr := out.Write(payload[:5])
				accepted += n
				if writeErr != nil {
					refused = writeErr
					return writeErr
				}
			}
		}
		return nil
	}
	c := registry{oras: transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}, repository: "ghcr.io/example/trachuan-release"}
	if _, _, _, err = c.fetchImage(context.Background(), "v0.1.1"); err == nil || refused == nil || accepted != 10 {
		t.Fatalf("streamed %d bytes past a %d-byte layer: %v", accepted, len(payload), err)
	}
}

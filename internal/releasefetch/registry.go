package releasefetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

type registry struct {
	oras       transport
	repository string
}

type artifactKind int

const (
	corpusArtifact artifactKind = iota
	imageArtifact
)

func (k artifactKind) titles() []string {
	if k == imageArtifact {
		return []string{"manifest.json", "manifest.sigstore.json", "host-bundle.tar.gz"}
	}
	return []string{"manifest.json", "manifest.sigstore.json"}
}
func (k artifactKind) limit(title string) (int64, bool) {
	switch title {
	case "manifest.json":
		return 1024 * 1024, true
	case "manifest.sigstore.json":
		return 2 * 1024 * 1024, true
	case "host-bundle.tar.gz":
		return 16 * 1024 * 1024, k == imageArtifact
	}
	return 0, false
}
func (r registry) fetch(ctx context.Context, tag string) ([]byte, []byte, error) {
	fetched, err := r.fetchLayers(ctx, tag, corpusArtifact)
	if err != nil {
		return nil, nil, err
	}
	return fetched[0], fetched[1], nil
}
func (r registry) fetchImage(ctx context.Context, tag string) ([]byte, []byte, []byte, error) {
	fetched, err := r.fetchLayers(ctx, tag, imageArtifact)
	if err != nil {
		return nil, nil, nil, err
	}
	return fetched[0], fetched[1], fetched[2], nil
}
func (r registry) fetchLayers(ctx context.Context, tag string, kind artifactKind) ([][]byte, error) {
	if !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`).MatchString(tag) {
		return nil, errors.New("invalid release tag")
	}
	var resolved bytes.Buffer
	if err := r.oras.call(ctx, []string{"resolve", r.repository + ":" + tag}, &boundedWriter{out: &resolved, remaining: 256}); err != nil {
		return nil, err
	}
	digest := strings.TrimSpace(resolved.String())
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(digest) {
		return nil, errors.New("invalid artifact digest")
	}
	var artifact bytes.Buffer
	if err := r.oras.call(ctx, []string{"manifest", "fetch", r.repository + "@" + digest}, &boundedWriter{out: &artifact, remaining: 1024 * 1024}); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(artifact.Bytes())
	if "sha256:"+hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("artifact manifest digest mismatch")
	}
	layers, err := parseArtifactKind(artifact.Bytes(), kind)
	if err != nil {
		return nil, err
	}
	fetched := make([][]byte, 0, len(layers))
	for _, name := range kind.titles() {
		d := layers[name]
		var b bytes.Buffer
		if err = r.oras.call(ctx, []string{"blob", "fetch", "--output", "-", r.repository + "@" + d.Digest}, &boundedWriter{out: &b, remaining: d.Size}); err != nil {
			return nil, err
		}
		if err = checkLayer(b.Bytes(), d); err != nil {
			return nil, err
		}
		fetched = append(fetched, b.Bytes())
	}
	return fetched, nil
}

type descriptor struct {
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	Annotations map[string]string `json:"annotations"`
}

func parseArtifact(data []byte) (map[string]descriptor, error) {
	return parseArtifactKind(data, corpusArtifact)
}
func parseArtifactKind(data []byte, kind artifactKind) (map[string]descriptor, error) {
	if len(data) == 0 || len(data) > 1024*1024 {
		return nil, errors.New("invalid artifact manifest size")
	}
	var obj struct {
		ArtifactType string       `json:"artifactType"`
		Layers       []descriptor `json:"layers"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&obj); err != nil {
		return nil, errors.New("invalid artifact manifest")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("invalid artifact manifest")
	}
	artifactType, invalid := "application/vnd.trachuan.corpus-release.v1", "invalid corpus artifact"
	if kind == imageArtifact {
		artifactType, invalid = "application/vnd.trachuan.release.v1", "invalid image artifact"
	}
	if obj.ArtifactType != artifactType || len(obj.Layers) != len(kind.titles()) {
		return nil, errors.New(invalid)
	}
	out := map[string]descriptor{}
	for _, d := range obj.Layers {
		name := d.Annotations["org.opencontainers.image.title"]
		limit, known := kind.limit(name)
		if !known {
			return nil, errors.New("invalid artifact layer")
		}
		if _, ok := out[name]; ok {
			return nil, errors.New("duplicate artifact layer")
		}
		if d.Size < 1 || d.Size > limit || !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(d.Digest) {
			return nil, errors.New("invalid artifact layer")
		}
		out[name] = d
	}
	if len(out) != len(kind.titles()) {
		return nil, errors.New("missing artifact layer")
	}
	return out, nil
}
func checkLayer(data []byte, d descriptor) error {
	sum := sha256.Sum256(data)
	if int64(len(data)) != d.Size || "sha256:"+hex.EncodeToString(sum[:]) != d.Digest {
		return errors.New("artifact layer mismatch")
	}
	return nil
}

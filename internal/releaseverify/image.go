package releaseverify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"unicode/utf8"
)

const imageFields = "kind version repository commit ref release sequence target images upstream host_bundle corpus_release rollback_target"

type imageManifestError struct{ class string }

func (e *imageManifestError) Error() string { return "invalid image manifest: " + e.class }

type ImageResult struct {
	Result
	Commit, Release string
	HostBundle      []byte
	Descriptor      []byte
	HasDescriptor   bool
}

func ValidImageRelease(tag string) bool {
	return matches(tag, `v[0-9]+\.[0-9]+\.[0-9]+`)
}

func ImageRepository() (string, error) {
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		return "", err
	}
	return p.releaseRepository, nil
}

func VerifyImage(ctx context.Context, tag string, manifest, bundle, hostBundle []byte) (*ImageResult, error) {
	if !ValidImageRelease(tag) {
		return nil, errors.New("invalid image release")
	}
	home, err := accountHome()
	if err != nil {
		return nil, err
	}
	return verifyImageManaged(ctx, home, tag, manifest, bundle, hostBundle, stagedCosign, runCommand)
}

func verifyImageManaged(ctx context.Context, home, tag string, manifest, bundle, hostBundle []byte, executable func(string) (string, error), runner commandRunner) (*ImageResult, error) {
	m, err := openManaged(home, false)
	if err != nil {
		return nil, err
	}
	defer m.Close()
	return verifyImageBytes(ctx, tag, manifest, bundle, hostBundle, func() ([]byte, error) {
		return m.root(false)
	}, m.path, executable, runner)
}

func verifyImageBytes(ctx context.Context, tag string, manifest, bundle, hostBundle []byte, loadRoot func() ([]byte, error), stagingParent string, executable func(string) (string, error), runner commandRunner) (*ImageResult, error) {
	if len(hostBundle) == 0 || len(hostBundle) > hostBundleLimit {
		return nil, errors.New("invalid host bundle size")
	}
	hostBundle = bytes.Clone(hostBundle)
	result, err := verifyBytes(ctx, Image, "", tag, manifest, bundle, loadRoot, stagingParent, executable, runner)
	if err != nil {
		return nil, err
	}
	metadata := result.Manifest["host_bundle"].(map[string]any)
	contents, err := readHostBundle(hostBundle, metadata["sha256"].(string), metadata["size"].(json.Number))
	if err != nil {
		return nil, err
	}
	ref := result.Manifest["ref"].(string)
	return &ImageResult{Result: *result, Commit: result.Manifest["commit"].(string), Release: ref[len("refs/tags/"):], HostBundle: hostBundle, Descriptor: contents.descriptor, HasDescriptor: contents.present}, nil
}

func imageFlags(p policy, repository, ref, commit string) []string {
	return []string{"--certificate-identity-regexp", p.releaseIdentity[repository], "--certificate-oidc-issuer", p.issuer, "--certificate-github-workflow-repository", repository, "--certificate-github-workflow-ref", ref, "--certificate-github-workflow-sha", commit}
}

func imageManifestFor(data []byte, country, tag string) (Manifest, error) {
	if country != "" {
		return nil, errors.New("invalid image release identity")
	}
	if len(data) == 0 || len(data) > 1024*1024 {
		return nil, errors.New("invalid manifest size")
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		return nil, errors.New("invalid embedded policy")
	}
	m, err := parseImageManifest(data, tag, p)
	if err != nil {
		return nil, err
	}
	return Manifest(m), nil
}

func parseImageManifest(data []byte, requested string, p policy) (map[string]any, error) {
	refuse := func(class string) (map[string]any, error) {
		return nil, &imageManifestError{class}
	}
	if !utf8.Valid(data) {
		return refuse("json")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return refuse("json")
	}
	if _, err = d.Token(); err != io.EOF {
		return refuse("json")
	}
	m, ok := v.(map[string]any)
	version, _ := m["version"].(json.Number)
	if !ok || (version != "1" && version != "2") {
		return refuse("version")
	}
	required := imageFields
	if version == "2" {
		required += " query_model"
	}
	if _, ok = fields(m, required, ""); !ok {
		return refuse("fields")
	}
	if version == "2" {
		if class := imageVersion2(m, p); class != "" {
			return refuse(class)
		}
	} else if m["corpus_release"] != nil {
		return refuse("pair")
	}
	repository, ok := m["repository"].(string)
	if !ok || !slices.Contains(p.repositories, repository) {
		return refuse("repository")
	}
	for _, check := range []struct {
		key  string
		want any
	}{{"kind", "trachuan.image-release"}, {"target", "production"}, {"rollback_target", nil}} {
		if m[check.key] != check.want {
			return refuse(check.key)
		}
	}
	if !matches(m["commit"], `[0-9a-f]{40}`) {
		return refuse("commit")
	}
	if !matches(m["ref"], `refs/tags/v[0-9]+\.[0-9]+\.[0-9]+`) {
		return refuse("ref")
	}
	ref := m["ref"].(string)
	if m["release"] != ref[len("refs/tags/"):] {
		return refuse("release")
	}
	if !positive(m["sequence"]) {
		return refuse("sequence")
	}
	if !imageReferences(m, p.images[repository], p.upstream) {
		return refuse("images")
	}
	bundle, ok := fields(m["host_bundle"], "sha256 size", "")
	if !ok || !hash(bundle["sha256"]) || !positive(bundle["size"]) {
		return refuse("host_bundle")
	}
	if out, canonicalErr := canonical(m); canonicalErr != nil || !bytes.Equal(out, data) {
		return refuse("canonical")
	}
	if requested != "" && requested != ref[len("refs/tags/"):] {
		return refuse("requested")
	}
	return m, nil
}

func imageVersion2(m map[string]any, p policy) string {
	model, ok := fields(m["query_model"], "bundle_sha256 bundle_size query_hash", "")
	if !ok || !hash(model["bundle_sha256"]) || !hash(model["query_hash"]) || !positive(model["bundle_size"]) {
		return "model"
	}
	if m["corpus_release"] == nil {
		return ""
	}
	pair, ok := fields(m["corpus_release"], "law", "frameworks")
	if !ok {
		return "pair"
	}
	if _, framed := pair["frameworks"]; framed && p.frameworksRepository == "" {
		return "pair"
	}
	for kind, value := range pair {
		keys := "rel manifest_sha256 artifact_digest"
		if kind == "law" {
			keys += " country"
		}
		entry, valid := fields(value, keys, "")
		if !valid || (kind == "law" && (entry["country"] != "vn" || !release(entry["rel"]))) || (kind == "frameworks" && !validFrameworksPrevious(entry["rel"])) {
			return "pair"
		}
		if !hash(entry["manifest_sha256"]) || !matches(entry["artifact_digest"], `sha256:[0-9a-f]{64}`) {
			return "pair"
		}
	}
	return ""
}

func imageReferences(m map[string]any, images, upstream map[string]string) bool {
	actual, ok := m["images"].(map[string]any)
	if !ok || len(actual) != len(images) {
		return false
	}
	for name, value := range actual {
		listed, known := images[name]
		if !known || !matches(value, regexp.QuoteMeta(listed)+`@sha256:[0-9a-f]{64}`) {
			return false
		}
	}
	actual, ok = m["upstream"].(map[string]any)
	if !ok {
		return false
	}
	_, connector := actual["cloudflared"]
	if _, caddy := actual["caddy"]; !caddy || len(actual) > 2 || (len(actual) == 2 && !connector) {
		return false
	}
	for name, value := range actual {
		listed, known := upstream[name]
		if !known || !matches(value, regexp.QuoteMeta(listed)+`@sha256:[0-9a-f]{64}`) {
			return false
		}
	}
	return true
}

func stringValues(block map[string]any) map[string]string {
	out := make(map[string]string, len(block))
	for key, value := range block {
		out[key], _ = value.(string)
	}
	return out
}

func keyedStrings(all map[string]map[string]string, key string, block map[string]any) map[string]map[string]string {
	if all == nil {
		all = map[string]map[string]string{}
	}
	all[key] = stringValues(block)
	return all
}

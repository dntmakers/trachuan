package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const imageCommit = "0123456789abcdef0123456789abcdef01234567"

func generateImage(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: generator image <output-directory>")
	}
	out := args[0]
	if err := os.MkdirAll(out, 0700); err != nil {
		return err
	}
	bundle, err := imageHostBundle()
	if err != nil {
		return err
	}
	manifest, tampered := imageManifest(bundle, 120), imageManifest(bundle, 121)
	for name, data := range map[string][]byte{"host-bundle.tar.gz": bundle, "manifest.json": manifest, "tampered-manifest.json": tampered} {
		if err = os.WriteFile(filepath.Join(out, name), data, 0644); err != nil {
			return err
		}
	}
	g, err := newGenerator(out)
	if err != nil {
		return err
	}
	workflow := "https://github.com/dntmakers/trachuan/.github/workflows/"
	normal := claims{issuer: "https://token.actions.githubusercontent.com", identity: workflow + "images.yml@refs/tags/v0.1.1", repository: "dntmakers/trachuan", ref: "refs/tags/v0.1.1", sha: imageCommit}
	cases := map[string]claims{"valid": normal}
	c := normal
	c.identity, c.ref = mainWorkflow("rollback.yml"), "refs/heads/main"
	cases["rollback"] = c
	c = normal
	c.identity = workflow + "rollback.yml@refs/tags/v0.1.1"
	cases["rollback-tag"] = c
	c = normal
	c.identity, c.ref = mainWorkflow("images.yml"), "refs/heads/main"
	cases["branch"] = c
	c = normal
	c.identity, c.ref = workflow+"images.yml@refs/tags/v0.1.2", "refs/tags/v0.1.2"
	cases["wrong-ref"] = c
	c = normal
	c.sha = "cccccccccccccccccccccccccccccccccccccccc"
	cases["wrong-sha"] = c
	c = normal
	c.repository = "unknown/repo"
	cases["wrong-repository"] = c
	c = normal
	c.issuer = "https://issuer.invalid"
	cases["wrong-issuer"] = c
	c = normal
	c.identity, c.ref = mainWorkflow("corpus-release.yml"), "refs/heads/main"
	cases["corpus"] = c
	for name, claim := range cases {
		signed, signErr := g.sign(manifest, claim)
		if signErr != nil {
			return fmt.Errorf("%s: %w", name, signErr)
		}
		if err = os.WriteFile(filepath.Join(out, name+".json"), signed, 0644); err != nil {
			return err
		}
	}
	return nil
}

func imageHostBundle() ([]byte, error) {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": imageCommit}}); err != nil {
		return nil, err
	}
	for _, name := range []string{"deploy/", "deploy/host/", "deploy/host/quadlet/"} {
		if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0755}); err != nil {
			return nil, err
		}
	}
	files := []struct{ name, data string }{
		{"deploy/host/deploy-policy.json", `{"version":1}` + "\n"},
		{"deploy/host/install.sh", "#!/bin/bash\n"},
		{"deploy/host/quadlet/trachuan-postgres.container", "Image=@POSTGRES_IMAGE@\n"},
		{"deploy/host/server.env", "GOOGLE_CLIENT_ID=public\n"},
		{"deploy/host/web.env", "NITRO_HOST=127.0.0.1\n"},
		{"deploy/host/workshop-contracts.json", `{"version":1,"baselines":{"batch_response_v2":{"reader_floor":101,"producer_floor":101}},"enable":["batch_response_v2"]}` + "\n"},
	}
	for _, f := range files {
		if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: f.name, Mode: 0644, Size: int64(len(f.data))}); err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.data)); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func imageManifest(bundle []byte, sequence int) []byte {
	sum := sha256.Sum256(bundle)
	image := func(name, digit string) string {
		return `"` + name + `":"ghcr.io/dntmakers/trachuan-` + name + `@sha256:` + strings.Repeat(digit, 64) + `"`
	}
	return []byte(fmt.Sprintf(`{"commit":"%s","corpus_release":null,"host_bundle":{"sha256":"%s","size":%d},"images":{%s,%s,%s,%s},"kind":"trachuan.image-release","ref":"refs/tags/v0.1.1","release":"v0.1.1","repository":"dntmakers/trachuan","rollback_target":null,"sequence":%d,"target":"production","upstream":{"caddy":"docker.io/library/caddy@sha256:%s"},"version":1}`,
		imageCommit, hex.EncodeToString(sum[:]), len(bundle), image("postgres", "4"), image("queryembed", "3"), image("server", "1"), image("web", "2"), sequence, strings.Repeat("5", 64)))
}

package releaseverify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type Result struct {
	Manifest      Manifest
	ManifestBytes []byte
	BundleBytes   []byte
	SHA256        string
}
type commandRunner func(context.Context, string, []string, []byte, []string) error

func Verify(ctx context.Context, kind Kind, country, rel string, manifest, bundle []byte) (*Result, error) {
	if kind != Law && kind != Frameworks {
		return nil, ErrUnsupportedKind
	}
	home, err := accountHome()
	if err != nil {
		return nil, err
	}
	return verifyManaged(ctx, home, kind, country, rel, manifest, bundle, stagedCosign, runCommand)
}
func stagedCosign(dir string) (string, error) {
	destination := filepath.Join(dir, "cosign")
	if err := stageCosign(os.Getenv("CORPUS_COSIGN"), destination); err != nil {
		return "", err
	}
	return destination, nil
}
func verifyManaged(ctx context.Context, home string, kind Kind, country, rel string, manifest, bundle []byte, executable func(string) (string, error), runner commandRunner) (*Result, error) {
	if kind != Law && kind != Frameworks && kind != Image {
		return nil, ErrUnsupportedKind
	}
	m, err := openManaged(home, false)
	if err != nil {
		return nil, err
	}
	defer m.Close()
	return verifyBytes(ctx, kind, country, rel, manifest, bundle, func() ([]byte, error) {
		return m.root(false)
	}, m.path, executable, runner)
}
func verifyBytes(ctx context.Context, kind Kind, country, rel string, manifest, bundle []byte, loadRoot func() ([]byte, error), stagingParent string, executable func(string) (string, error), runner commandRunner) (*Result, error) {
	if kind != Law && kind != Frameworks && kind != Image {
		return nil, ErrUnsupportedKind
	}
	if len(manifest) == 0 || len(manifest) > 1024*1024 {
		return nil, errors.New("invalid manifest size")
	}
	if len(bundle) == 0 || len(bundle) > 2*1024*1024 {
		return nil, errors.New("invalid bundle size")
	}
	manifest = bytes.Clone(manifest)
	bundle = bytes.Clone(bundle)
	obj, err := parseManifest(manifest, kind, country, rel)
	if err != nil {
		return nil, err
	}
	if !currentBundle(bundle) {
		return nil, errors.New("unsupported bundle format")
	}
	root, err := loadRoot()
	if err != nil {
		return nil, err
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		return nil, errors.New("invalid embedded policy")
	}
	dir, err := os.MkdirTemp(stagingParent, "trachuan-verify-")
	if err != nil {
		return nil, errors.New("cannot create verification directory")
	}
	defer func() { _ = os.RemoveAll(dir) }()
	bundlePath, rootCopy := filepath.Join(dir, "bundle.json"), filepath.Join(dir, "root.json")
	if err = os.WriteFile(bundlePath, bundle, 0600); err != nil {
		return nil, errors.New("cannot stage bundle")
	}
	if err = os.WriteFile(rootCopy, root, 0600); err != nil {
		return nil, errors.New("cannot stage trust root")
	}
	path, err := executable(dir)
	if err != nil {
		return nil, errors.New("cannot prepare cosign")
	}
	repo := obj["repository"].(string)
	commit := obj["commit"].(string)
	args := []string{"verify-blob", "--bundle", bundlePath, "--trusted-root", rootCopy}
	if kind == Frameworks {
		p.corpusIdentity = p.frameworksIdentity
	}
	if kind == Image {
		args = append(args, imageFlags(p, repo, obj["ref"].(string), commit)...)
	} else {
		args = append(args, certificateFlags(p, repo, commit)...)
	}
	args = append(args, "-")
	env := []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin"}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err = runner(deadline, path, args, manifest, env); err != nil {
		return nil, errors.New("cosign verification failed")
	}
	hash := sha256.Sum256(manifest)
	return &Result{Manifest: obj, ManifestBytes: manifest, BundleBytes: bundle, SHA256: hex.EncodeToString(hash[:])}, nil
}
func certificateFlags(p policy, repository, commit string) []string {
	return []string{"--certificate-identity-regexp", p.corpusIdentity[repository], "--certificate-oidc-issuer", p.issuer, "--certificate-github-workflow-repository", repository, "--certificate-github-workflow-ref", "refs/heads/main", "--certificate-github-workflow-sha", commit}
}
func runCommand(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(stdin)
	return cmd.Run()
}

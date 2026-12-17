package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

const (
	MaxPreviousReportBytes   = 16 * 1024 * 1024
	MaxPreviousIdentityBytes = downstream.MaxFileBytes
	MaxPreviousManifestBytes = 1 << 20
	MaxPreviousSigstoreBytes = 2 << 20
)

type predecessorVerifier func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error)

type verifiedPredecessor struct {
	rel, caseHash string
	report        []byte
	identity      []byte
	manifest      []byte
	bundle        []byte
}

func resolvePredecessorVerifier(verify predecessorVerifier) predecessorVerifier {
	if verify != nil {
		return verify
	}
	return releaseverify.Verify
}

func snapshotForRun(ctx context.Context, base, dir, sourceDir string, request DatabaseRequest, options RunOptions, stage *stagedOutputs, pair recipePair, data []byte) (map[string]*string, error) {
	rel := request.Rel
	if rel == "" {
		if candidate := filepath.Base(base); releaseverify.ValidFrameworksRelease(candidate) {
			rel = candidate
		}
	}
	inputs, err := snapshotWithPredecessor(ctx, dir, sourceDir, request.WorkDir, rel, options.ParserTable, stage, pair, options.OCRCapture, options.OCRPageCounter, data, options.verifyPredecessor, options.skipPredecessor, options.LawReleases, options.law)
	if err != nil {
		return nil, err
	}
	if options.runMode() != ordinaryMode {
		if err = writeFile(dir, runModeFile, []byte(options.runMode()), stage); err != nil {
			return nil, err
		}
		hash := digest([]byte(options.runMode()))
		inputs[runModeFile] = &hash
	}
	return inputs, nil
}

func inspectPrivateInput(root *os.Root, sourceDir, name string) (bool, error) {
	info, err := root.Lstat(name)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return false, unsafePathError{fmt.Errorf("%s must not be a symlink", name)}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, hide("inspect "+name, err)
	}
	checked, err := checkedSourceFile(sourceDir, name)
	if err != nil {
		return false, err
	}
	if checked != name {
		return false, unsafePathError{fmt.Errorf("%s is reached through a symlink", name)}
	}
	info, err = root.Lstat(checked)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, hide("inspect "+name, err)
	}
	if !info.Mode().IsRegular() {
		return false, unsafePathError{fmt.Errorf("%s is not a regular file", name)}
	}
	return true, nil
}

func verifyStagedPredecessor(ctx context.Context, root *os.Root, sourceDir, work, currentRel string, verify predecessorVerifier) (*verifiedPredecessor, error) {
	reportPresent, err := inspectPrivateInput(root, sourceDir, previousReportInput)
	if err != nil {
		return nil, err
	}
	identityPresent, err := inspectPrivateInput(root, sourceDir, previousIdentityInput)
	if err != nil {
		return nil, err
	}
	if !reportPresent && !identityPresent {
		return nil, nil
	}
	if !reportPresent {
		return nil, fmt.Errorf("previous identity requires previous report")
	}
	if !identityPresent {
		return nil, fmt.Errorf("previous report requires previous identity")
	}
	if !releaseverify.ValidFrameworksRelease(currentRel) {
		return nil, fmt.Errorf("invalid current release for predecessor")
	}
	reportBytes, err := readPrivateInputFile(root, previousReportInput, MaxPreviousReportBytes, "previous report")
	if err != nil {
		return nil, hide("read previous report", err)
	}
	ref, previous, err := parsePreviousReport(reportBytes, "")
	if err != nil {
		return nil, err
	}
	if !releaseverify.ValidFrameworksRelease(ref.Rel) {
		return nil, fmt.Errorf("invalid previous report release")
	}
	if ref.Rel == currentRel {
		return nil, fmt.Errorf("previous report release equals current release")
	}
	manifestBytes, bundleBytes, err := readPredecessorPair(work, ref.Rel)
	if err != nil {
		return nil, err
	}
	verified, err := resolvePredecessorVerifier(verify)(ctx, releaseverify.Frameworks, "", ref.Rel, manifestBytes, bundleBytes)
	if err != nil {
		return nil, hide("verify previous release", err)
	}
	reportSHA, identitySHA, err := extractPredecessorDigests(verified, ref.Rel)
	if err != nil {
		return nil, err
	}
	if digest(reportBytes) != reportSHA {
		return nil, fmt.Errorf("previous report digest mismatch")
	}
	identityBytes, err := readPrivateInputFile(root, previousIdentityInput, MaxPreviousIdentityBytes, "previous identity")
	if err != nil {
		return nil, hide("read previous identity", err)
	}
	if digest(identityBytes) != identitySHA {
		return nil, fmt.Errorf("previous identity digest mismatch")
	}
	parsed, err := downstream.ReadIdentity(bytes.NewReader(identityBytes))
	if err != nil {
		return nil, hide("validate previous identity", err)
	}
	if parsed.Header.Rel != ref.Rel {
		return nil, fmt.Errorf("previous identity release mismatch")
	}
	return &verifiedPredecessor{
		rel: ref.Rel, caseHash: previous.CaseFileSHA256,
		report:   reportBytes,
		identity: identityBytes,
		manifest: bytes.Clone(verified.ManifestBytes),
		bundle:   bytes.Clone(verified.BundleBytes),
	}, nil
}

func readPredecessorPair(work, rel string) ([]byte, []byte, error) {
	if work == "" {
		return nil, nil, fmt.Errorf("work directory is required")
	}
	checkedWork, err := checkedDir(work)
	if err != nil {
		return nil, nil, err
	}
	inputsPath := filepath.Join(checkedWork, "release-inputs")
	checkedInputs, err := checkedDir(inputsPath)
	if err != nil {
		return nil, nil, err
	}
	if checkedInputs != inputsPath || !contained(checkedInputs, checkedWork) {
		return nil, nil, unsafePathError{fmt.Errorf("release inputs directory must not be a symlink")}
	}
	pairName := "frameworks-" + rel
	pairPath := filepath.Join(inputsPath, pairName)
	checkedPair, err := checkedDir(pairPath)
	if err != nil {
		return nil, nil, err
	}
	if checkedPair != pairPath || !contained(checkedPair, checkedWork) {
		return nil, nil, unsafePathError{fmt.Errorf("release pair directory must not be a symlink")}
	}
	workRoot, err := os.OpenRoot(checkedWork)
	if err != nil {
		return nil, nil, hide("open work directory", err)
	}
	defer func() { _ = workRoot.Close() }()
	info, err := workRoot.Lstat("release-inputs")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("release inputs directory missing")
	}
	if err != nil {
		return nil, nil, hide("inspect release inputs", err)
	}
	if !info.IsDir() {
		return nil, nil, unsafePathError{fmt.Errorf("release inputs is not a directory")}
	}
	inputsRoot, err := workRoot.OpenRoot("release-inputs")
	if err != nil {
		return nil, nil, hide("open release inputs", err)
	}
	defer func() { _ = inputsRoot.Close() }()
	info, err = inputsRoot.Lstat(pairName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("release pair directory missing")
	}
	if err != nil {
		return nil, nil, hide("inspect release pair", err)
	}
	if !info.IsDir() {
		return nil, nil, unsafePathError{fmt.Errorf("release pair is not a directory")}
	}
	pairRoot, err := inputsRoot.OpenRoot(pairName)
	if err != nil {
		return nil, nil, hide("open release pair", err)
	}
	defer func() { _ = pairRoot.Close() }()
	dirFile, err := pairRoot.Open(".")
	if err != nil {
		return nil, nil, hide("inspect release pair", err)
	}
	var names []string
	for len(names) < 3 {
		chunk, readErr := dirFile.Readdirnames(3 - len(names))
		names = append(names, chunk...)
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			_ = dirFile.Close()
			return nil, nil, fmt.Errorf("cannot read release pair directory")
		}
	}
	if err = dirFile.Close(); err != nil {
		return nil, nil, fmt.Errorf("cannot read release pair directory")
	}
	if len(names) > 2 {
		return nil, nil, fmt.Errorf("extra entry in release pair directory")
	}
	if len(names) < 2 {
		return nil, nil, fmt.Errorf("missing entry in release pair directory")
	}
	seen := map[string]bool{}
	for _, name := range names {
		if name != "manifest.json" && name != "manifest.sigstore.json" || seen[name] {
			return nil, nil, fmt.Errorf("unexpected release pair entry")
		}
		seen[name] = true
	}
	manifestBytes, err := readPairFile(pairRoot, "manifest.json", MaxPreviousManifestBytes, "previous manifest")
	if err != nil {
		return nil, nil, err
	}
	bundleBytes, err := readPairFile(pairRoot, "manifest.sigstore.json", MaxPreviousSigstoreBytes, "previous sigstore bundle")
	if err != nil {
		return nil, nil, err
	}
	return manifestBytes, bundleBytes, nil
}

func readPairFile(root *os.Root, name string, limit int64, label string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, hide("inspect "+label, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, unsafePathError{fmt.Errorf("%s must not be a symlink", label)}
	}
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, hide("open "+label, err)
	}
	defer func() { _ = f.Close() }()
	info, err = f.Stat()
	if err != nil {
		return nil, hide("stat "+label, err)
	}
	if !info.Mode().IsRegular() {
		return nil, unsafePathError{fmt.Errorf("%s is not a regular file", label)}
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s exceeds size limit", label)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, hide("read "+label, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s grew past size limit", label)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty %s", label)
	}
	return data, nil
}

func extractPredecessorDigests(verified *releaseverify.Result, expectedRel string) (string, string, error) {
	if verified == nil || verified.Manifest == nil {
		return "", "", fmt.Errorf("missing verified previous manifest")
	}
	if len(verified.ManifestBytes) == 0 || int64(len(verified.ManifestBytes)) > MaxPreviousManifestBytes {
		return "", "", fmt.Errorf("invalid verified previous manifest size")
	}
	if len(verified.BundleBytes) == 0 || int64(len(verified.BundleBytes)) > MaxPreviousSigstoreBytes {
		return "", "", fmt.Errorf("invalid verified previous bundle size")
	}
	manifestRel, ok := verified.Manifest["rel"].(string)
	if !ok || manifestRel != expectedRel {
		return "", "", fmt.Errorf("verified previous manifest release mismatch")
	}
	reportObj, ok := verified.Manifest["report"].(map[string]any)
	if !ok {
		return "", "", fmt.Errorf("verified previous manifest missing report")
	}
	passed, ok := reportObj["quality_pass"].(bool)
	if !ok || !passed {
		return "", "", fmt.Errorf("verified previous report did not pass")
	}
	reportSHA, ok := reportObj["sha256"].(string)
	if !ok || !isLowerHex64(reportSHA) {
		return "", "", fmt.Errorf("verified previous manifest invalid report digest")
	}
	downObj, ok := verified.Manifest["downstream"].(map[string]any)
	if !ok {
		return "", "", fmt.Errorf("verified previous manifest missing downstream")
	}
	downVersion, ok := downObj["version"].(json.Number)
	if !ok || downVersion != json.Number("1") {
		return "", "", fmt.Errorf("verified previous manifest invalid downstream version")
	}
	identitySHA, ok := downObj["identity_sha256"].(string)
	if !ok || !isLowerHex64(identitySHA) {
		return "", "", fmt.Errorf("verified previous manifest invalid identity digest")
	}
	changesSHA, ok := downObj["changes_sha256"].(string)
	if !ok || !isLowerHex64(changesSHA) {
		return "", "", fmt.Errorf("verified previous manifest invalid changes digest")
	}
	return reportSHA, identitySHA, nil
}

func freezePredecessor(dir string, stage *stagedOutputs, pred *verifiedPredecessor) error {
	if pred == nil {
		return nil
	}
	files := []struct {
		name string
		data []byte
	}{
		{previousReportInput, pred.report},
		{previousIdentityInput, pred.identity},
		{previousManifestInput, pred.manifest},
		{previousSigstoreInput, pred.bundle},
	}
	for _, f := range files {
		if err := writeFile(dir, f.name, f.data, stage); err != nil {
			return err
		}
	}
	return nil
}

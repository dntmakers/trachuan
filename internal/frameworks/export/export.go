package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/releaseverify"
)

type Request struct {
	Rel              string
	WorkDir          string
	SignedReleaseDir string
	OutDir           string
}

type verifierFunc func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error)

type signedReleaseMetadata struct {
	rel            string
	previous       *string
	identitySHA256 string
	changesSHA256  string
	manifestBytes  []byte
	bundleBytes    []byte
}

type bundleFile struct {
	name string
	data []byte
}

func resolveVerifier(verify verifierFunc) verifierFunc {
	if verify != nil {
		return verify
	}
	return releaseverify.Verify
}

func digestHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func Export(ctx context.Context, req Request) error {
	return exportWith(ctx, req, nil, nil)
}

func exportWith(ctx context.Context, req Request, verify verifierFunc, configureStaging func(*staging)) error {
	if err := ctx.Err(); err != nil {
		return errors.New("export cancelled")
	}
	if !releaseverify.ValidFrameworksRelease(req.Rel) {
		return errors.New("invalid frameworks release")
	}
	if req.WorkDir == "" {
		return errors.New("FRAMEWORKS_WORK_DIR is required")
	}
	if !isCleanAbsPath(req.OutDir) {
		return errors.New("output path must be absolute and clean")
	}
	if err := checkWorkInputPath(req.WorkDir, "work directory"); err != nil {
		return err
	}
	if err := checkWorkInputPath(req.SignedReleaseDir, "signed release directory"); err != nil {
		return err
	}
	relDirPath := filepath.Join(req.WorkDir, req.Rel)
	if err := checkWorkInputPath(relDirPath, "release run directory"); err != nil {
		return err
	}
	evalDirPath := filepath.Join(relDirPath, "evaluate")
	if err := checkWorkInputPath(evalDirPath, "evaluate directory"); err != nil {
		return err
	}

	outParent, err := openSafeDirectory(filepath.Dir(req.OutDir), true)
	if err != nil {
		return err
	}
	defer func() { _ = outParent.Close() }()

	workDir, err := openSafeDirectory(req.WorkDir, false)
	if err != nil {
		return err
	}
	defer func() { _ = workDir.Close() }()

	signedDir, err := openSafeDirectory(req.SignedReleaseDir, false)
	if err != nil {
		return err
	}
	defer func() { _ = signedDir.Close() }()

	if err = checkOutputTarget(outParent, filepath.Base(req.OutDir), workDir, signedDir); err != nil {
		return err
	}

	signedMeta, err := verifySignedPairDir(ctx, signedDir, req.Rel, verify)
	if err != nil {
		return err
	}
	identityBytes, changesBytes, err := readEvaluatedSidecars(workDir, req.Rel)
	if err != nil {
		return err
	}
	changesHeader, err := validateSidecarsAgainstSigned(req.Rel, signedMeta, identityBytes, changesBytes)
	if err != nil {
		return err
	}
	exportManifestBytes, err := buildExportManifest(req.Rel, changesHeader.Previous, identityBytes, changesBytes)
	if err != nil {
		return err
	}

	files := []bundleFile{
		{IdentityFilename, identityBytes},
		{ChangesFilename, changesBytes},
		{ExportManifestFilename, exportManifestBytes},
		{ReleaseManifestFilename, signedMeta.manifestBytes},
		{ReleaseSigstoreFilename, signedMeta.bundleBytes},
	}
	return writeAndPublishBundle(ctx, outParent, filepath.Base(req.OutDir), files, configureStaging)
}

func writeAndPublishBundle(ctx context.Context, outParent *os.File, targetName string, files []bundleFile, configureStaging func(*staging)) (retErr error) {
	if err := ctx.Err(); err != nil {
		return errors.New("export cancelled")
	}
	stage, err := newStaging(outParent, targetName)
	if err != nil {
		return err
	}
	if configureStaging != nil {
		configureStaging(stage)
	}
	defer func() {
		if closeErr := stage.close(); closeErr != nil {
			retErr = errors.Join(retErr, errors.New("staging cleanup failed"))
		}
	}()

	expectedSizes := make(map[string]int64, len(files))
	for _, f := range files {
		if writeErr := stage.writeFile(f.name, f.data); writeErr != nil {
			return writeErr
		}
		expectedSizes[f.name] = int64(len(f.data))
	}
	return stage.publish(ctx, expectedSizes)
}

func verifySignedPairDir(ctx context.Context, dir *os.File, rel string, verify verifierFunc) (signedReleaseMetadata, error) {
	if err := checkExactEntries(int(dir.Fd()), []string{"manifest.json", "manifest.sigstore.json"}, "signed release directory"); err != nil {
		return signedReleaseMetadata{}, err
	}
	manifestBytes, err := readRegularAt(int(dir.Fd()), "manifest.json", MaxManifestBytes)
	if err != nil {
		return signedReleaseMetadata{}, err
	}
	bundleBytes, err := readRegularAt(int(dir.Fd()), "manifest.sigstore.json", MaxBundleBytes)
	if err != nil {
		return signedReleaseMetadata{}, err
	}
	result, err := resolveVerifier(verify)(ctx, releaseverify.Frameworks, "", rel, manifestBytes, bundleBytes)
	if err != nil {
		return signedReleaseMetadata{}, errors.New("verify signed release failed")
	}
	return extractSignedMetadata(result, rel)
}

func extractSignedMetadata(verified *releaseverify.Result, expectedRel string) (signedReleaseMetadata, error) {
	if verified == nil || verified.Manifest == nil {
		return signedReleaseMetadata{}, errors.New("missing verified signed manifest")
	}
	if len(verified.ManifestBytes) == 0 || int64(len(verified.ManifestBytes)) > MaxManifestBytes {
		return signedReleaseMetadata{}, errors.New("invalid verified manifest size")
	}
	if len(verified.BundleBytes) == 0 || int64(len(verified.BundleBytes)) > MaxBundleBytes {
		return signedReleaseMetadata{}, errors.New("invalid verified bundle size")
	}
	if verified.SHA256 != digestHex(verified.ManifestBytes) {
		return signedReleaseMetadata{}, errors.New("verified manifest digest mismatch")
	}
	m := verified.Manifest
	if m["kind"] != "trachuan.corpus-release" || m["version"] != json.Number("1") || m["corpus_kind"] != CorpusKind {
		return signedReleaseMetadata{}, errors.New("invalid signed manifest identity")
	}
	manifestRel, ok := m["rel"].(string)
	if !ok || manifestRel != expectedRel {
		return signedReleaseMetadata{}, errors.New("signed manifest release mismatch")
	}
	var previous *string
	rawPrev, hasPrev := m["previous"]
	if !hasPrev {
		return signedReleaseMetadata{}, errors.New("signed manifest missing previous")
	}
	if rawPrev != nil {
		prevStr, prevOK := rawPrev.(string)
		if !prevOK || !releaseverify.ValidFrameworksRelease(prevStr) || prevStr == expectedRel {
			return signedReleaseMetadata{}, errors.New("invalid signed manifest previous")
		}
		previous = &prevStr
	}
	reportObj, ok := m["report"].(map[string]any)
	if !ok {
		return signedReleaseMetadata{}, errors.New("signed manifest missing report")
	}
	passed, ok := reportObj["quality_pass"].(bool)
	if !ok || !passed {
		return signedReleaseMetadata{}, errors.New("signed manifest report did not pass")
	}
	downObj, ok := m["downstream"].(map[string]any)
	if !ok {
		return signedReleaseMetadata{}, errors.New("signed manifest missing downstream")
	}
	downVersion, ok := downObj["version"].(json.Number)
	if !ok || downVersion != json.Number("1") {
		return signedReleaseMetadata{}, errors.New("unsupported signed manifest downstream version")
	}
	identitySHA, ok := downObj["identity_sha256"].(string)
	if !ok || !lowerHex64Pattern.MatchString(identitySHA) {
		return signedReleaseMetadata{}, errors.New("invalid signed manifest identity digest")
	}
	changesSHA, ok := downObj["changes_sha256"].(string)
	if !ok || !lowerHex64Pattern.MatchString(changesSHA) {
		return signedReleaseMetadata{}, errors.New("invalid signed manifest changes digest")
	}
	return signedReleaseMetadata{
		rel:            manifestRel,
		previous:       previous,
		identitySHA256: identitySHA,
		changesSHA256:  changesSHA,
		manifestBytes:  bytes.Clone(verified.ManifestBytes),
		bundleBytes:    bytes.Clone(verified.BundleBytes),
	}, nil
}

func readEvaluatedSidecars(work *os.File, rel string) ([]byte, []byte, error) {
	relDir, err := openChildDirectory(int(work.Fd()), rel, "release run directory")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = relDir.Close() }()

	evalDir, err := openChildDirectory(int(relDir.Fd()), "evaluate", "evaluate directory")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = evalDir.Close() }()

	identityBytes, err := readRegularAt(int(evalDir.Fd()), IdentityFilename, downstream.MaxFileBytes)
	if err != nil {
		return nil, nil, err
	}
	changesBytes, err := readRegularAt(int(evalDir.Fd()), ChangesFilename, downstream.MaxFileBytes)
	if err != nil {
		return nil, nil, err
	}
	return identityBytes, changesBytes, nil
}

func validateSidecarsAgainstSigned(rel string, signed signedReleaseMetadata, identityBytes, changesBytes []byte) (downstream.ChangesHeader, error) {
	if digestHex(identityBytes) != signed.identitySHA256 {
		return downstream.ChangesHeader{}, errors.New("identity digest mismatch")
	}
	if digestHex(changesBytes) != signed.changesSHA256 {
		return downstream.ChangesHeader{}, errors.New("changes digest mismatch")
	}
	identity, err := downstream.ReadIdentity(bytes.NewReader(identityBytes))
	if err != nil {
		return downstream.ChangesHeader{}, sanitizeIdentityError(err)
	}
	if identity.Header.Rel != rel {
		return downstream.ChangesHeader{}, errors.New("identity header release mismatch")
	}
	changes, err := downstream.ReadChanges(bytes.NewReader(changesBytes))
	if err != nil {
		return downstream.ChangesHeader{}, sanitizeChangesError(err)
	}
	if changes.Header.Rel != rel {
		return downstream.ChangesHeader{}, errors.New("changes header release mismatch")
	}
	if err = checkPredecessorAgreement(signed.previous, changes.Header); err != nil {
		return downstream.ChangesHeader{}, err
	}
	return changes.Header, nil
}

func checkPredecessorAgreement(manifestPrevious *string, changesHeader downstream.ChangesHeader) error {
	if manifestPrevious == nil {
		if changesHeader.Previous != nil || !changesHeader.Baseline {
			return errors.New("unexpected predecessor in changes header")
		}
		return nil
	}
	if changesHeader.Previous == nil || changesHeader.Baseline {
		return errors.New("missing predecessor in changes header")
	}
	if changesHeader.Previous.Rel != *manifestPrevious {
		return errors.New("predecessor mismatch between signed manifest and changes header")
	}
	return nil
}

func buildExportManifest(rel string, previous *downstream.PreviousRelease, identityBytes, changesBytes []byte) ([]byte, error) {
	m := ExportManifest{
		Kind:       ManifestKind,
		Version:    ManifestVersion,
		CorpusKind: CorpusKind,
		Rel:        rel,
		Previous:   previous,
		Files: map[string]FileDigest{
			IdentityFilename: {SHA256: digestHex(identityBytes), Size: int64(len(identityBytes))},
			ChangesFilename:  {SHA256: digestHex(changesBytes), Size: int64(len(changesBytes))},
		},
	}
	return MarshalManifest(m)
}

func sanitizeIdentityError(err error) error {
	if strings.Contains(err.Error(), "unsupported identity version") {
		return errors.New("unsupported identity format version")
	}
	return errors.New("identity schema validation failed")
}

func sanitizeChangesError(err error) error {
	if strings.Contains(err.Error(), "unsupported changes version") {
		return errors.New("unsupported changes format version")
	}
	return errors.New("changes schema validation failed")
}

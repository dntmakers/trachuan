package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/releaseverify"
)

type verifiedLawInput interface {
	Release() lawinput.ReleaseEntry
	ManifestBytes() []byte
	BundleBytes() []byte
	Close() error
}

type lawInputVerifier func(context.Context, lawinput.Selection) (verifiedLawInput, error)

type lawInputRestorer func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error)

type lawRunOptions struct {
	verify          lawInputVerifier
	restore         lawInputRestorer
	verifySignature predecessorVerifier
	extraTargets    map[string][]lawinput.Target
}

type neededLawCountry struct {
	country string
	bytes   []byte
	targets []lawinput.Target
}

type frozenLawCountry struct {
	entry      lawRelease
	knowledge  []byte
	manifest   []byte
	bundle     []byte
	projection []byte
}

func defaultLawInputVerify(ctx context.Context, sel lawinput.Selection) (verifiedLawInput, error) {
	return lawinput.Verify(ctx, sel)
}

func defaultLawInputRestore(ctx context.Context, verified verifiedLawInput, targets []lawinput.Target, cfg lawinput.RestoreConfig) (lawinput.Result, error) {
	realVerified, ok := verified.(*lawinput.Verified)
	if !ok {
		return lawinput.Result{}, fmt.Errorf("unexpected verified law input")
	}
	return lawinput.Restore(ctx, realVerified, targets, cfg)
}

func resolveLawInputVerifier(verify lawInputVerifier) lawInputVerifier {
	if verify != nil {
		return verify
	}
	return defaultLawInputVerify
}

func resolveLawInputRestorer(restore lawInputRestorer) lawInputRestorer {
	if restore != nil {
		return restore
	}
	return defaultLawInputRestore
}

func resolveLawSignatureVerifier(verify predecessorVerifier) predecessorVerifier {
	if verify != nil {
		return verify
	}
	return releaseverify.Verify
}

func lawRestoreConfig(cfg Config) (lawinput.RestoreConfig, error) {
	if cfg.WorkDir == "" {
		return lawinput.RestoreConfig{}, fmt.Errorf("work directory is required")
	}
	checkedWork, err := checkedDir(cfg.WorkDir)
	if err != nil {
		return lawinput.RestoreConfig{}, err
	}
	tmpInput := cfg.TempDir
	if tmpInput == "" {
		tmpInput = filepath.Join(checkedWork, "tmp")
	}
	tmp, err := checkedDir(tmpInput)
	if err != nil {
		return lawinput.RestoreConfig{}, err
	}
	if !contained(tmp, checkedWork) {
		return lawinput.RestoreConfig{}, unsafePathError{fmt.Errorf("temporary directory outside work directory")}
	}
	if err = makeDirectory(tmp); err != nil {
		return lawinput.RestoreConfig{}, err
	}
	return lawinput.NewRestoreConfig(
		cfg.BuilderDatabaseURL,
		cfg.BuilderTemplate,
		cfg.PgRestorePath,
		tmp,
	), nil
}

func lawKnowledgeInput(country string) string {
	return "sources/" + country + "-knowledge.yaml"
}

func lawManifestInput(country string) string {
	return "law/" + country + "/manifest.json"
}

func lawSigstoreInput(country string) string {
	return "law/" + country + "/manifest.sigstore.json"
}

func lawProjectionInput(country string) string {
	return "law/" + country + "/projection.json"
}

func lawFrozenInputs(country string) []string {
	return []string{
		lawKnowledgeInput(country),
		lawManifestInput(country),
		lawSigstoreInput(country),
		lawProjectionInput(country),
	}
}

func isLawSnapshotKey(key string) bool {
	if strings.HasPrefix(key, "law/") {
		return true
	}
	return strings.HasPrefix(key, "sources/") && strings.HasSuffix(key, "-knowledge.yaml")
}

func lawInputLimit(name string) int64 {
	if strings.HasPrefix(name, "sources/") && strings.HasSuffix(name, "-knowledge.yaml") {
		cc := strings.TrimSuffix(strings.TrimPrefix(name, "sources/"), "-knowledge.yaml")
		if isCountryCode(cc) {
			return knowledge.MaxFileBytes
		}
		return -1
	}
	if !strings.HasPrefix(name, "law/") {
		return -1
	}
	rest := strings.TrimPrefix(name, "law/")
	cc, file, ok := strings.Cut(rest, "/")
	if !ok || !isCountryCode(cc) {
		return -1
	}
	switch file {
	case "manifest.json":
		return lawinput.MaxManifestBytes
	case "manifest.sigstore.json":
		return lawinput.MaxBundleBytes
	case "projection.json":
		return lawinput.MaxProjectionBytes
	}
	return -1
}

func discoverLawKnowledge(sourcesPath string, extraTargets map[string][]lawinput.Target) ([]neededLawCountry, error) {
	if sourcesPath == "" {
		return nil, fmt.Errorf("sources directory is required")
	}
	checkedSources, err := checkedDir(sourcesPath)
	if err != nil {
		return nil, err
	}
	sourcesRoot, err := os.OpenRoot(checkedSources)
	if err != nil {
		return nil, hide("open sources directory", err)
	}
	defer func() { _ = sourcesRoot.Close() }()
	sourcesDir, err := sourcesRoot.Open(".")
	if err != nil {
		return nil, hide("open sources root", err)
	}
	defer func() { _ = sourcesDir.Close() }()
	entries, err := sourcesDir.ReadDir(-1)
	if err != nil {
		return nil, hide("read sources directory", err)
	}
	onDisk := make(map[string]bool)
	var countries []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, "-knowledge.yaml") {
			continue
		}
		cc := strings.TrimSuffix(name, "-knowledge.yaml")
		if !isCountryCode(cc) {
			return nil, fmt.Errorf("invalid knowledge file country code")
		}
		onDisk[cc] = true
		countries = append(countries, cc)
	}
	countries, err = mergeExtraLawCountries(countries, onDisk, extraTargets)
	if err != nil {
		return nil, err
	}
	slices.Sort(countries)
	var needed []neededLawCountry
	for _, cc := range countries {
		extra := extraTargets[cc]
		if !onDisk[cc] {
			needed = append(needed, neededLawCountry{
				country: cc,
				bytes:   []byte("[]\n"),
				targets: mergeLawTargets(nil, extra),
			})
			continue
		}
		fileName := cc + "-knowledge.yaml"
		info, statErr := sourcesRoot.Lstat(fileName)
		if statErr != nil {
			return nil, hide("inspect knowledge file", statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, unsafePathError{fmt.Errorf("knowledge file for %s must not be a symlink", cc)}
		}
		if !info.Mode().IsRegular() {
			return nil, unsafePathError{fmt.Errorf("knowledge file for %s is not a regular file", cc)}
		}
		data, readErr := readPrivateInputFile(sourcesRoot, fileName, knowledge.MaxFileBytes, "knowledge")
		if readErr != nil {
			return nil, hide("read knowledge file", readErr)
		}
		parsed, parseErr := knowledge.Parse(cc, data)
		if parseErr != nil {
			return nil, hide("parse knowledge "+cc, parseErr)
		}
		if len(parsed.ControlLawLinks) == 0 && len(extra) == 0 {
			continue
		}
		needed = append(needed, neededLawCountry{
			country: cc,
			bytes:   data,
			targets: mergeLawTargets(distinctLawTargets(parsed.ControlLawLinks), extra),
		})
	}
	return needed, nil
}

func prepareLawInputs(ctx context.Context, cfg Config, selections []lawinput.Selection, opts lawRunOptions) ([]frozenLawCountry, error) {
	selected, err := validateLawSelections(selections)
	if err != nil {
		return nil, err
	}
	needed, err := discoverLawKnowledge(filepath.Dir(cfg.RegistryPath), opts.extraTargets)
	if err != nil {
		return nil, err
	}
	selByCountry := make(map[string]lawinput.Selection, len(selected))
	for _, sel := range selected {
		selByCountry[sel.Country] = sel
	}
	needByCountry := make(map[string]bool, len(needed))
	for _, need := range needed {
		needByCountry[need.country] = true
		if _, ok := selByCountry[need.country]; !ok {
			return nil, fmt.Errorf("missing law release selection for country %s", need.country)
		}
	}
	for _, sel := range selected {
		if !needByCountry[sel.Country] {
			return nil, fmt.Errorf("extra law release selection for country %s", sel.Country)
		}
	}
	if len(needed) == 0 {
		return nil, nil
	}
	restoreCfg, err := lawRestoreConfig(cfg)
	if err != nil {
		return nil, err
	}
	verify := resolveLawInputVerifier(opts.verify)
	restore := resolveLawInputRestorer(opts.restore)
	frozen := make([]frozenLawCountry, 0, len(needed))
	for _, need := range needed {
		item, itemErr := prepareOneLawCountry(ctx, need, selByCountry[need.country], restoreCfg, verify, restore)
		if itemErr != nil {
			return nil, itemErr
		}
		frozen = append(frozen, item)
	}
	return frozen, nil
}

func prepareOneLawCountry(ctx context.Context, need neededLawCountry, sel lawinput.Selection, cfg lawinput.RestoreConfig, verify lawInputVerifier, restore lawInputRestorer) (out frozenLawCountry, err error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return frozenLawCountry{}, ctxErr
	}
	verified, err := verify(ctx, sel)
	if err != nil {
		return frozenLawCountry{}, hide("verify law release "+sel.Country, err)
	}
	if verified == nil {
		return frozenLawCountry{}, fmt.Errorf("missing verified law release for %s", sel.Country)
	}
	defer func() {
		if closeErr := verified.Close(); closeErr != nil && err == nil {
			err = hide("close verified law release "+sel.Country, closeErr)
		}
	}()
	rel := verified.Release()
	if rel.Country != sel.Country || rel.Rel != sel.Rel {
		return frozenLawCountry{}, fmt.Errorf("verified law release identity mismatch for %s", sel.Country)
	}
	if rel.Sequence <= 0 || rel.SchemaVersion != 9 || !isLowerHex64(rel.ManifestSHA256) || !isLowerHex64(rel.DumpSHA256) || rel.DumpSize <= 0 || rel.DumpSize > lawinput.MaxDumpBytes {
		return frozenLawCountry{}, fmt.Errorf("invalid verified law release metadata for %s", sel.Country)
	}
	manifestBytes := verified.ManifestBytes()
	bundleBytes := verified.BundleBytes()
	if len(manifestBytes) == 0 || int64(len(manifestBytes)) > lawinput.MaxManifestBytes || len(bundleBytes) == 0 || int64(len(bundleBytes)) > lawinput.MaxBundleBytes {
		return frozenLawCountry{}, fmt.Errorf("invalid verified law buffers for %s", sel.Country)
	}
	if digest(manifestBytes) != rel.ManifestSHA256 {
		return frozenLawCountry{}, fmt.Errorf("verified law manifest digest mismatch for %s", sel.Country)
	}
	res, err := restore(ctx, verified, need.targets, cfg)
	if err != nil {
		return frozenLawCountry{}, hide("restore law release "+sel.Country, err)
	}
	if err = matchProjectionTargets(need.targets, res.Projection); err != nil {
		return frozenLawCountry{}, err
	}
	projBytes, err := lawinput.MarshalProjection(res.Projection)
	if err != nil {
		return frozenLawCountry{}, hide("marshal law projection "+sel.Country, err)
	}
	return frozenLawCountry{
		entry: lawRelease{
			Country:       rel.Country,
			Rel:           rel.Rel,
			Sequence:      rel.Sequence,
			ManifestSHA:   rel.ManifestSHA256,
			DumpSHA:       rel.DumpSHA256,
			DumpSize:      rel.DumpSize,
			SchemaVersion: rel.SchemaVersion,
		},
		knowledge:  bytes.Clone(need.bytes),
		manifest:   bytes.Clone(manifestBytes),
		bundle:     bytes.Clone(bundleBytes),
		projection: projBytes,
	}, nil
}

func freezeLawInputs(dir string, stage *stagedOutputs, frozen []frozenLawCountry) error {
	entries := make([]lawRelease, 0, len(frozen))
	for _, item := range frozen {
		cc := item.entry.Country
		files := []struct {
			name string
			data []byte
		}{
			{lawKnowledgeInput(cc), item.knowledge},
			{lawManifestInput(cc), item.manifest},
			{lawSigstoreInput(cc), item.bundle},
			{lawProjectionInput(cc), item.projection},
		}
		for _, f := range files {
			if err := writeFile(dir, f.name, f.data, stage); err != nil {
				return err
			}
		}
		entries = append(entries, item.entry)
	}
	if stage != nil {
		stage.lawReleases = entries
	}
	return nil
}

func addFrozenLawInputs(dir string, inputs map[string]*string, releases []lawRelease) error {
	for _, entry := range releases {
		for _, name := range lawFrozenInputs(entry.Country) {
			data, err := readSnapshotFile(dir, name)
			if err != nil {
				return err
			}
			hash := digest(data)
			inputs[name] = &hash
		}
	}
	return nil
}

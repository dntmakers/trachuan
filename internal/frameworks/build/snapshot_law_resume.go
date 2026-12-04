package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/releaseverify"
)

func validateExistingSnapshot(ctx context.Context, parseInputs *snapshotParseInputs, r recipe, inputs map[string]*string, options RunOptions) error {
	if err := validateFrozenSnapshot(parseInputs, r, inputs); err != nil {
		return err
	}
	if err := verifySnapshotOCR(parseInputs, options.OCRCapture); err != nil {
		return err
	}
	return verifyFrozenLawInputs(ctx, parseInputs, options)
}

func verifyFrozenLawInputs(ctx context.Context, frozen *snapshotParseInputs, options RunOptions) error {
	selected, err := validateLawSelections(options.LawReleases)
	if err != nil {
		return err
	}
	if frozen.manifest.Recipe.Version != 4 {
		if len(selected) > 0 {
			return fmt.Errorf("law release selections require snapshot version 4")
		}
		return nil
	}
	var releases []lawRelease
	if frozen.manifest.LawReleases != nil {
		releases = *frozen.manifest.LawReleases
	}
	if len(selected) > 0 {
		if len(selected) != len(releases) {
			return fmt.Errorf("law release selections count does not match frozen snapshot")
		}
		for i, sel := range selected {
			if sel.Country != releases[i].Country || sel.Rel != releases[i].Rel {
				return fmt.Errorf("law release selection for %s does not match frozen snapshot", sel.Country)
			}
		}
	}
	if len(releases) == 0 {
		return nil
	}
	sigVerify := resolveLawSignatureVerifier(options.law.verifySignature)
	dirVerify := resolveLawInputVerifier(options.law.verify)
	for i, entry := range releases {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		knowledgeBytes, readErr := frozen.read(lawKnowledgeInput(entry.Country), false)
		if readErr != nil {
			return readErr
		}
		manifestBytes, readErr := frozen.read(lawManifestInput(entry.Country), false)
		if readErr != nil {
			return readErr
		}
		bundleBytes, readErr := frozen.read(lawSigstoreInput(entry.Country), false)
		if readErr != nil {
			return readErr
		}
		projectionBytes, readErr := frozen.read(lawProjectionInput(entry.Country), false)
		if readErr != nil {
			return readErr
		}
		if digest(manifestBytes) != entry.ManifestSHA {
			return fmt.Errorf("frozen law manifest digest mismatch for %s", entry.Country)
		}
		verified, verifyErr := sigVerify(ctx, releaseverify.Law, entry.Country, entry.Rel, manifestBytes, bundleBytes)
		if verifyErr != nil {
			return hide("verify frozen law release "+entry.Country, verifyErr)
		}
		if matchErr := verifyFrozenLawResult(entry, manifestBytes, bundleBytes, verified); matchErr != nil {
			return matchErr
		}
		parsedKnowledge, parseErr := knowledge.Parse(entry.Country, knowledgeBytes)
		if parseErr != nil {
			return hide("parse frozen knowledge "+entry.Country, parseErr)
		}
		if len(parsedKnowledge.ControlLawLinks) == 0 {
			return fmt.Errorf("frozen knowledge for %s has no control law links", entry.Country)
		}
		proj, projErr := lawinput.ParseProjection(projectionBytes)
		if projErr != nil {
			return hide("parse frozen law projection "+entry.Country, projErr)
		}
		if targetErr := matchProjectionTargets(distinctLawTargets(parsedKnowledge.ControlLawLinks), proj); targetErr != nil {
			return targetErr
		}
		if len(selected) > 0 {
			if retryErr := verifyRetryLawSelection(ctx, selected[i], entry, manifestBytes, bundleBytes, dirVerify); retryErr != nil {
				return retryErr
			}
		}
	}
	return nil
}

func verifyRetryLawSelection(ctx context.Context, sel lawinput.Selection, entry lawRelease, frozenManifest, frozenBundle []byte, verify lawInputVerifier) (err error) {
	verified, err := verify(ctx, sel)
	if err != nil {
		return hide("verify law release "+sel.Country, err)
	}
	if verified == nil {
		return fmt.Errorf("missing verified law release for %s", sel.Country)
	}
	defer func() {
		if closeErr := verified.Close(); closeErr != nil && err == nil {
			err = hide("close verified law release "+sel.Country, closeErr)
		}
	}()
	want := lawinput.ReleaseEntry{
		Country:        entry.Country,
		Rel:            entry.Rel,
		Sequence:       entry.Sequence,
		ManifestSHA256: entry.ManifestSHA,
		DumpSHA256:     entry.DumpSHA,
		DumpSize:       entry.DumpSize,
		SchemaVersion:  entry.SchemaVersion,
	}
	if verified.Release() != want {
		return fmt.Errorf("selected law release for %s does not match frozen release", sel.Country)
	}
	if !bytes.Equal(verified.ManifestBytes(), frozenManifest) || !bytes.Equal(verified.BundleBytes(), frozenBundle) {
		return fmt.Errorf("selected law release bytes for %s do not match frozen inputs", sel.Country)
	}
	return nil
}

func verifyFrozenLawResult(entry lawRelease, manifestBytes, bundleBytes []byte, verified *releaseverify.Result) error {
	if verified == nil || verified.Manifest == nil {
		return fmt.Errorf("missing verified frozen law manifest for %s", entry.Country)
	}
	if !bytes.Equal(verified.ManifestBytes, manifestBytes) || !bytes.Equal(verified.BundleBytes, bundleBytes) || verified.SHA256 != entry.ManifestSHA {
		return fmt.Errorf("verified frozen law buffers mismatch for %s", entry.Country)
	}
	m := verified.Manifest
	country, ok := m["country"].(string)
	if !ok || country != entry.Country {
		return fmt.Errorf("verified frozen law country mismatch")
	}
	rel, ok := m["rel"].(string)
	if !ok || rel != entry.Rel {
		return fmt.Errorf("verified frozen law release mismatch")
	}
	seq, ok := jsonNumberInt64(m["sequence"])
	if !ok || seq != entry.Sequence {
		return fmt.Errorf("verified frozen law sequence mismatch")
	}
	schemaVersion, ok := jsonNumberInt64(m["schema_version"])
	if !ok || schemaVersion != int64(entry.SchemaVersion) || entry.SchemaVersion != 9 {
		return fmt.Errorf("verified frozen law schema mismatch")
	}
	dumpObj, ok := m["dump"].(map[string]any)
	if !ok {
		return fmt.Errorf("verified frozen law dump metadata missing")
	}
	dumpSHA, ok := dumpObj["sha256"].(string)
	if !ok || dumpSHA != entry.DumpSHA {
		return fmt.Errorf("verified frozen law dump digest mismatch")
	}
	dumpSize, ok := jsonNumberInt64(dumpObj["size"])
	if !ok || dumpSize != entry.DumpSize {
		return fmt.Errorf("verified frozen law dump size mismatch")
	}
	return nil
}

func jsonNumberInt64(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i <= 0 {
		return 0, false
	}
	return i, true
}

func matchProjectionTargets(expected []lawinput.Target, proj lawinput.Projection) error {
	if len(proj.Targets) != len(expected) {
		return fmt.Errorf("law projection targets do not match knowledge entries")
	}
	for i, want := range expected {
		got := proj.Targets[i]
		if got.DocumentKey != want.DocumentKey || got.Anchor != want.Anchor {
			return fmt.Errorf("law projection targets do not match knowledge entries")
		}
	}
	return nil
}

func validateLawSelections(selections []lawinput.Selection) ([]lawinput.Selection, error) {
	if len(selections) == 0 {
		return nil, nil
	}
	raw := make([]string, len(selections))
	for i, sel := range selections {
		if strings.ContainsAny(sel.Country, "/=") || strings.ContainsAny(sel.Rel, "/=") {
			return nil, fmt.Errorf("invalid law release selection")
		}
		raw[i] = sel.Country + "/" + sel.Rel + "=" + sel.Dir
	}
	return lawinput.ParseSelections(raw)
}

func distinctLawTargets(links []knowledge.ControlLawLink) []lawinput.Target {
	targets := make([]lawinput.Target, len(links))
	for i, link := range links {
		targets[i] = lawinput.Target{DocumentKey: link.TargetKey, Anchor: link.TargetAnchor}
	}
	return mergeLawTargets(targets, nil)
}

func mergeExtraLawCountries(countries []string, onDisk map[string]bool, extraTargets map[string][]lawinput.Target) ([]string, error) {
	for cc, extra := range extraTargets {
		if len(extra) == 0 {
			continue
		}
		if !isCountryCode(cc) {
			return nil, fmt.Errorf("invalid draft country code")
		}
		if !onDisk[cc] {
			countries = append(countries, cc)
		}
	}
	return countries, nil
}

func mergeLawTargets(base, extra []lawinput.Target) []lawinput.Target {
	targets := make([]lawinput.Target, 0, len(base)+len(extra))
	targets = append(targets, base...)
	targets = append(targets, extra...)
	slices.SortFunc(targets, func(a, b lawinput.Target) int {
		if cmp := strings.Compare(a.DocumentKey, b.DocumentKey); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Anchor, b.Anchor)
	})
	return slices.Compact(targets)
}

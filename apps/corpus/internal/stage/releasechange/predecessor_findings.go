package releasechange

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/internal/releaseverify"
)

func ExtractVerifiedManifest(res *releaseverify.Result, country, rel string) (VerifiedManifest, error) {
	if res == nil || res.Manifest == nil {
		return VerifiedManifest{}, refuse("signed manifest verification result is missing")
	}
	if len(res.ManifestBytes) == 0 || len(res.ManifestBytes) > ManifestSizeLimit {
		return VerifiedManifest{}, refuse("verified manifest bytes out of bounds")
	}
	if len(res.BundleBytes) == 0 || len(res.BundleBytes) > BundleSizeLimit {
		return VerifiedManifest{}, refuse("verified bundle bytes out of bounds")
	}
	if !validBareSHA256(res.SHA256) || sha256BytesHex(res.ManifestBytes) != res.SHA256 {
		return VerifiedManifest{}, refuse("verified manifest hash mismatch")
	}
	fromMap, err := extractManifestMap(res.Manifest, country, rel)
	if err != nil {
		return VerifiedManifest{}, err
	}
	fromBytes, err := parseCapsuleManifest(res.ManifestBytes, country, rel)
	if err != nil {
		return VerifiedManifest{}, refuse("verified manifest bytes disagree with parsed manifest: %v", err)
	}
	if fromMap.Country != fromBytes.Country || fromMap.Rel != fromBytes.Rel || fromMap.Previous != fromBytes.Previous ||
		fromMap.DumpSHA256 != fromBytes.DumpSHA256 || fromMap.BuildArtifactSHA256 != fromBytes.BuildArtifactSHA256 ||
		fromMap.ReportSHA256 != fromBytes.ReportSHA256 || fromMap.HasEvidence != fromBytes.HasEvidence ||
		fromMap.FindingsSHA256 != fromBytes.FindingsSHA256 || fromMap.IdentitySHA256 != fromBytes.IdentitySHA256 ||
		fromMap.ChangesSHA256 != fromBytes.ChangesSHA256 || compareJSONValuesEqual(fromMap.RetrievalRecipe, fromBytes.RetrievalRecipe) != nil {
		return VerifiedManifest{}, refuse("verified manifest map differs from verified manifest bytes")
	}
	return fromMap, nil
}

func extractManifestMap(m map[string]any, country, rel string) (VerifiedManifest, error) {
	gotCountry, ok := m["country"].(string)
	if !ok || !vCountryPattern.MatchString(gotCountry) || gotCountry != country {
		return VerifiedManifest{}, refuse("signed manifest country differs from %q", country)
	}
	gotRel, ok := m["rel"].(string)
	if !ok || gotRel != rel {
		return VerifiedManifest{}, refuse("signed manifest release differs from %q", rel)
	}
	if err := ValidateHistoricalRelease(gotRel); err != nil {
		return VerifiedManifest{}, err
	}
	previous, ok := m["previous"].(string)
	if !ok {
		return VerifiedManifest{}, refuse("signed manifest previous release missing")
	}
	if err := ValidateHistoricalRelease(previous); err != nil {
		return VerifiedManifest{}, err
	}
	if order, err := CompareVerifiedReleases(previous, gotRel); err != nil || order >= 0 {
		return VerifiedManifest{}, refuse("signed manifest previous %s must precede %s", previous, gotRel)
	}
	dump, ok := m["dump"].(map[string]any)
	if !ok {
		return VerifiedManifest{}, refuse("signed manifest dump missing")
	}
	dumpSHA, ok := dump["sha256"].(string)
	if !ok || !validBareSHA256(dumpSHA) {
		return VerifiedManifest{}, refuse("signed manifest dump hash invalid")
	}
	buildSHA, ok := m["build_artifact_sha256"].(string)
	if !ok || !validBareSHA256(buildSHA) {
		return VerifiedManifest{}, refuse("signed manifest build artifact hash invalid")
	}
	reportObj, ok := m["report"].(map[string]any)
	if !ok {
		return VerifiedManifest{}, refuse("signed manifest report missing")
	}
	reportSHA, ok := reportObj["sha256"].(string)
	if !ok || !validBareSHA256(reportSHA) {
		return VerifiedManifest{}, refuse("signed manifest report hash invalid")
	}
	if qualityPass, okPass := reportObj["quality_pass"].(bool); !okPass || !qualityPass {
		return VerifiedManifest{}, refuse("signed manifest report did not pass quality gate")
	}
	recipes, ok := m["recipes"].(map[string]any)
	if !ok {
		return VerifiedManifest{}, refuse("signed manifest recipes missing")
	}
	retrievalObj, ok := recipes["retrieval"].(map[string]any)
	if !ok || len(retrievalObj) == 0 {
		return VerifiedManifest{}, refuse("signed manifest retrieval recipe missing")
	}
	retrievalRaw, err := json.Marshal(retrievalObj)
	if err != nil {
		return VerifiedManifest{}, fmt.Errorf("encode signed retrieval recipe: %w", err)
	}
	out := VerifiedManifest{
		Country:             gotCountry,
		Rel:                 gotRel,
		Previous:            previous,
		DumpSHA256:          dumpSHA,
		BuildArtifactSHA256: buildSHA,
		ReportSHA256:        reportSHA,
		RetrievalRecipe:     retrievalRaw,
		FindingsSHA256:      noneValue,
		IdentitySHA256:      noneValue,
		ChangesSHA256:       noneValue,
	}
	if rawEvidence, present := m["evidence"]; present {
		ev, okEv := rawEvidence.(map[string]any)
		if !okEv || len(ev) != 3 {
			return VerifiedManifest{}, refuse("signed manifest evidence shape is invalid")
		}
		findingsSHA, okF := ev["findings_sha256"].(string)
		identitySHA, okI := ev["identity_sha256"].(string)
		changesSHA, okC := ev["changes_sha256"].(string)
		if !okF || !okI || !okC || !validBareSHA256(findingsSHA) || !validBareSHA256(identitySHA) || !validBareSHA256(changesSHA) {
			return VerifiedManifest{}, refuse("signed manifest evidence hashes are invalid")
		}
		out.HasEvidence = true
		out.FindingsSHA256 = findingsSHA
		out.IdentitySHA256 = identitySHA
		out.ChangesSHA256 = changesSHA
	}
	return out, nil
}

func VerifyPredecessorReport(reportBytes []byte, manifest VerifiedManifest, currentRel string) (*evaluation.Report, string, error) {
	if err := ValidateCurrentOptInRelease(manifest.Country, currentRel); err != nil {
		return nil, "", err
	}
	if len(reportBytes) == 0 || len(reportBytes) > ReportSizeLimit {
		return nil, "", refuse("predecessor report exceeds size limit")
	}
	digest := sha256BytesHex(reportBytes)
	if digest != manifest.ReportSHA256 {
		return nil, "", refuse("predecessor report hash differs from signed manifest")
	}
	report, err := evaluation.ParseDecisionReport(reportBytes)
	if err != nil {
		return nil, "", refuse("parse predecessor report: %v", err)
	}
	if report.Country != manifest.Country || report.Rel != manifest.Rel {
		return nil, "", refuse("predecessor report identity %s/%s differs from signed manifest %s/%s", report.Country, report.Rel, manifest.Country, manifest.Rel)
	}
	if order, cmpErr := CompareVerifiedReleases(report.Rel, currentRel); cmpErr != nil || order >= 0 {
		return nil, "", refuse("predecessor release %s is not below %s", report.Rel, currentRel)
	}
	if err = compareJSONValuesEqual(report.RetrievalRecipe, manifest.RetrievalRecipe); err != nil {
		return nil, "", refuse("predecessor report retrieval recipe differs from signed manifest: %v", err)
	}
	return &report, digest, nil
}

func ValidatePredecessorFindings(data []byte, manifest VerifiedManifest, currentRel string) (int, *FindingsFile, error) {
	if strconv.IntSize != 64 {
		return 0, nil, refuse("predecessor findings validation requires 64-bit reader")
	}
	if !manifest.HasEvidence {
		return 0, nil, refuse("unexpected findings for signed manifest without evidence")
	}
	if len(data) == 0 || len(data) > FindingsSizeLimit {
		return 0, nil, refuse("predecessor findings exceed size limit")
	}
	if sha256BytesHex(data) != manifest.FindingsSHA256 {
		return 0, nil, refuse("predecessor findings hash differs from signed manifest")
	}
	if err := PreflightOptInProofJSON(data); err != nil {
		return 0, nil, refuse("invalid predecessor findings JSON: %v", err)
	}
	var header struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return 0, nil, refuse("decode predecessor findings schema: %v", err)
	}
	switch header.Schema {
	case 2:
		file, err := ValidateHistoricalPredecessorWire(data, HistoricalFindingBindings{
			Release:             manifest.Rel,
			PreviousRelease:     manifest.Previous,
			CurrentRelease:      currentRel,
			DumpSHA256:          manifest.DumpSHA256,
			BuildArtifactSHA256: manifest.BuildArtifactSHA256,
			ReportSHA256:        manifest.ReportSHA256,
		})
		if err != nil {
			return 0, nil, refuse("invalid schema 2 predecessor findings: %v", err)
		}
		return 2, &file, nil
	case 3:
		file, err := DecodeFindingReview(data)
		if err != nil {
			return 0, nil, refuse("invalid schema 3 predecessor findings: %v", err)
		}
		if err = validateSchema3PredecessorFindings(file, manifest, currentRel); err != nil {
			return 0, nil, err
		}
		return 3, &file, nil
	default:
		return 0, nil, refuse("unsupported predecessor findings schema %d", header.Schema)
	}
}

func validateSchema3PredecessorFindings(file FindingsFile, manifest VerifiedManifest, currentRel string) error {
	if order, err := CompareVerifiedReleases(manifest.Rel, currentRel); err != nil || order >= 0 {
		return refuse("predecessor must precede current release")
	}
	if order, err := CompareVerifiedReleases(manifest.Previous, manifest.Rel); err != nil || order >= 0 {
		return refuse("invalid predecessor ancestry")
	}
	b := file.Bindings
	if b.Rel != manifest.Rel || b.PredecessorRel != manifest.Previous ||
		b.DumpSHA256 != hashPrefix+manifest.DumpSHA256 ||
		b.BuildArtifactSHA256 != hashPrefix+manifest.BuildArtifactSHA256 ||
		b.ReportSHA256 != hashPrefix+manifest.ReportSHA256 {
		return refuse("schema 3 predecessor bindings differ from signed manifest")
	}
	specs, err := reviewedSpecs(
		file.GapPolicy.Migrations[0].Mode,
		strings.TrimPrefix(b.DetectorRegistrySHA256, hashPrefix),
		strings.TrimPrefix(b.EvidenceRecipeSHA256, hashPrefix),
	)
	if err != nil {
		return refuse("invalid schema 3 predecessor profile: %v", err)
	}
	if len(file.Detectors) != len(specs) {
		return refuse("invalid schema 3 predecessor detector set")
	}
	for id, spec := range specs {
		count, ok := file.Detectors[id]
		if !ok || !count.Complete || count.Severity != spec.Severity || count.Observed < 0 || count.NotObservable < 0 || count.Excluded < 0 {
			return refuse("invalid schema 3 predecessor detector count")
		}
	}
	newKeys, err := coverageFindingKeys(file.New)
	if err != nil {
		return refuse("invalid schema 3 predecessor new keys: %v", err)
	}
	goneKeys, err := coverageFindingKeys(file.Gone)
	if err != nil {
		return refuse("invalid schema 3 predecessor gone keys: %v", err)
	}
	carriedKeys, err := coverageFindingKeys(file.Carried)
	if err != nil {
		return refuse("invalid schema 3 predecessor carried keys: %v", err)
	}
	found, expectedNew, expectedCarried := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, finding := range file.Findings {
		spec, ok := specs[finding.Detector]
		if !ok {
			return refuse("unknown schema 3 predecessor detector")
		}
		if err = validateReviewFinding(finding, spec, manifest.Rel, 3); err != nil {
			return refuse("invalid schema 3 predecessor finding: %v", err)
		}
		if finding.Carried || finding.FirstRel != manifest.Rel {
			if order, cmpErr := CompareVerifiedReleases(finding.FirstRel, manifest.Previous); cmpErr != nil || order > 0 {
				return refuse("invalid schema 3 inherited predecessor occurrence")
			}
		}
		if found[finding.Key] {
			return refuse("duplicate schema 3 predecessor finding")
		}
		found[finding.Key] = true
		if finding.Carried {
			expectedCarried[finding.Key] = true
		} else if finding.FirstRel == manifest.Rel {
			expectedNew[finding.Key] = true
		}
	}
	if !equalCoverageKeys(newKeys, expectedNew) || !equalCoverageKeys(carriedKeys, expectedCarried) {
		return refuse("invalid schema 3 predecessor finding accounting")
	}
	for key := range goneKeys {
		if found[key] || carriedKeys[key] {
			return refuse("invalid schema 3 predecessor gone key")
		}
	}
	lastID := ""
	occurrences := map[decisionOccurrence]bool{}
	for _, decision := range file.Unmatched {
		if err = validateFrozenDecision(decision); err != nil {
			return refuse("invalid schema 3 predecessor unmatched decision: %v", err)
		}
		occ := decisionIdentity(decision)
		if decision.ID <= lastID || occurrences[occ] {
			return refuse("invalid schema 3 predecessor unmatched decision order or occurrence")
		}
		lastID = decision.ID
		occurrences[occ] = true
	}
	return nil
}

func compareJSONValuesEqual(leftRaw, rightRaw []byte) error {
	left, err := decodeJSONWithNumbers(leftRaw)
	if err != nil {
		return err
	}
	right, err := decodeJSONWithNumbers(rightRaw)
	if err != nil {
		return err
	}
	if !jsonStrictEqual(left, right) {
		return fmt.Errorf("JSON objects differ")
	}
	return nil
}

func decodeJSONWithNumbers(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("trailing JSON")
	}
	return v, nil
}

func jsonStrictEqual(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			other, present := y[k]
			if !present || !jsonStrictEqual(v, other) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !jsonStrictEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case json.Number:
		y, ok := b.(json.Number)
		return ok && jsonNumbersEqual(x, y)
	}
	return reflect.DeepEqual(a, b)
}

func jsonNumbersEqual(a, b json.Number) bool {
	fa, fb := strings.ContainsAny(string(a), ".eE"), strings.ContainsAny(string(b), ".eE")
	if !fa && !fb {
		x, okA := new(big.Int).SetString(string(a), 10)
		y, okB := new(big.Int).SetString(string(b), 10)
		return okA && okB && x.Cmp(y) == 0
	}
	va, errA := strconv.ParseFloat(string(a), 64)
	vb, errB := strconv.ParseFloat(string(b), 64)
	if errA != nil || errB != nil || math.IsNaN(va) || math.IsNaN(vb) || math.IsInf(va, 0) || math.IsInf(vb, 0) {
		return false
	}
	return va == vb
}

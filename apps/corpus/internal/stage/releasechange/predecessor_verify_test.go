package releasechange

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
)

type syntheticPredecessorFixture struct {
	country       string
	currentRel    string
	prevRel       string
	olderRel      string
	dumpSHA       string
	buildSHA      string
	reportBytes   []byte
	reportSHA     string
	findingsBytes []byte
	findingsSHA   string
	identityBytes []byte
	identitySHA   string
	bundleBytes   []byte
	manifestBytes []byte
	result        *releaseverify.Result
}

func makeSyntheticReport(t *testing.T, country, rel string, recipe retrieval.Recipe, mutate func(map[string]any)) []byte {
	t.Helper()
	rawRecipe, err := recipe.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var recipeVal any
	if err = json.Unmarshal(rawRecipe, &recipeVal); err != nil {
		t.Fatal(err)
	}
	report := map[string]any{
		"version":          4,
		"scorer":           "agent-eval/6",
		"status":           "complete",
		"country":          country,
		"rel":              rel,
		"retrieval_recipe": recipeVal,
		"recipes":          map[string]string{"retrieval": recipe.Hash()},
	}
	if mutate != nil {
		mutate(report)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeSyntheticIdentity(t *testing.T, rel, dumpSHA, buildSHA, reportSHA string) []byte {
	t.Helper()
	header := IdentityHeader{
		Schema: 1,
		Bindings: IdentityBindings{
			Rel:                 rel,
			DumpSHA256:          "sha256:" + dumpSHA,
			BuildArtifactSHA256: "sha256:" + buildSHA,
			ReportSHA256:        "sha256:" + reportSHA,
		},
	}
	hBytes, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"type":"document","key":"vn:vbpl:2099001","number_norm":"1/2099/TT","status_class":"in_force","eff_from":"2099-01-01","eff_to":null,"is_current":true,"validity_conflict":false,"text_source":"source_tree","text_complete":true}`
	return append(append(hBytes, '\n'), append([]byte(doc), '\n')...)
}

func makeSyntheticSchema2Findings(t *testing.T, rel, olderRel, dumpSHA, buildSHA, reportSHA string) []byte {
	t.Helper()
	key, err := hashIdentity([]any{detector.UnmatchedOperativeClaim, detector.SubjectClaim, []string{"vn:vbpl:1", "dieu-1", "0"}, ""})
	if err != nil {
		t.Fatal(err)
	}
	fp := "sha256:" + strings.Repeat("f", 64)
	payload := map[string]any{
		"schema": 2,
		"bindings": map[string]any{
			"rel":                         rel,
			"dump_sha256":                 "sha256:" + dumpSHA,
			"build_artifact_sha256":       "sha256:" + buildSHA,
			"report_sha256":               "sha256:" + reportSHA,
			"detector_registry_sha256":    "sha256:53c5f4b2ba02ce3ffa7c98ec15b4efa4ba9878047f8af85d9ed41bdfdd639534",
			"predecessor_rel":             olderRel,
			"predecessor_findings_sha256": "none",
		},
		"detectors": map[string]any{
			"external_report":                   map[string]any{"complete": true, "severity": "review", "observed": 0, "not_observable": 0, "excluded": 0},
			"partial_without_provision_effect":  map[string]any{"complete": true, "severity": "info", "observed": 0, "not_observable": 0, "excluded": 0},
			"raw_field_not_normalized":          map[string]any{"complete": true, "severity": "info", "observed": 0, "not_observable": 0, "excluded": 0},
			"relation_kind_disagreement":        map[string]any{"complete": true, "severity": "review", "observed": 0, "not_observable": 0, "excluded": 0},
			"unmatched_operative_claim":         map[string]any{"complete": true, "severity": "review", "observed": 1, "not_observable": 0, "excluded": 0},
			"waived_document_without_relations": map[string]any{"complete": true, "severity": "info", "observed": 0, "not_observable": 0, "excluded": 0},
		},
		"findings": []any{
			map[string]any{
				"key":           key,
				"detector":      "unmatched_operative_claim",
				"subject":       map[string]any{"type": "claim", "fields": []string{"vn:vbpl:1", "dieu-1", "0"}},
				"discriminator": "",
				"fingerprint":   fp,
				"semantics":     1,
				"severity":      "info",
				"first_rel":     olderRel,
				"status":        "accepted",
				"carried":       true,
			},
		},
		"new":       []string{},
		"gone":      []string{},
		"carried":   []string{key},
		"unmatched": []any{},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeSyntheticSchema3Findings(t *testing.T, mode, rel, olderRel, dumpSHA, buildSHA, reportSHA string) []byte {
	t.Helper()
	registrySHA, recipeSHA, err := detector.GapProfilePins(mode)
	if err != nil {
		t.Fatal(err)
	}
	specs, err := detector.CheckedGapProfile(mode, registrySHA, recipeSHA)
	if err != nil {
		t.Fatal(err)
	}
	detectorsMap := map[string]any{}
	for _, spec := range specs {
		detectorsMap[spec.ID] = map[string]any{"complete": true, "severity": string(spec.Severity), "observed": 0, "not_observable": 0, "excluded": 0}
	}
	stageGaps := [][]string{}
	stageGapsSHA, err := hashIdentity(stageGaps)
	if err != nil {
		t.Fatal(err)
	}
	claimKey, err := hashIdentity([]any{detector.UnmatchedOperativeClaim, detector.SubjectClaim, []string{"vn:vbpl:1", "dieu-1", "0"}, ""})
	if err != nil {
		t.Fatal(err)
	}
	fp := "sha256:" + strings.Repeat("e", 64)
	payload := map[string]any{
		"schema": 3,
		"gap_policy": map[string]any{
			"registry_sha256": detector.MigrationRegistryHash(),
			"migrations":      []any{map[string]any{"name": "knowledge-stale/1", "kind": "knowledge_stale", "mode": mode}},
		},
		"bindings": map[string]any{
			"rel":                         rel,
			"dump_sha256":                 "sha256:" + dumpSHA,
			"build_artifact_sha256":       "sha256:" + buildSHA,
			"report_sha256":               "sha256:" + reportSHA,
			"detector_registry_sha256":    "sha256:" + registrySHA,
			"evidence_recipe_sha256":      "sha256:" + recipeSHA,
			"stage_gaps_sha256":           stageGapsSHA,
			"predecessor_rel":             olderRel,
			"predecessor_findings_sha256": "none",
		},
		"detectors": detectorsMap,
		"findings": []any{
			map[string]any{
				"key":           claimKey,
				"detector":      "unmatched_operative_claim",
				"subject":       map[string]any{"type": "claim", "fields": []string{"vn:vbpl:1", "dieu-1", "0"}},
				"discriminator": "",
				"fingerprint":   fp,
				"semantics":     1,
				"severity":      "review",
				"first_rel":     rel,
				"status":        "open",
				"carried":       false,
			},
		},
		"new":        []string{claimKey},
		"gone":       []string{},
		"carried":    []string{},
		"unmatched":  []any{},
		"stage_gaps": []any{},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeSyntheticFixture(t *testing.T, schema int, mode string, hasEvidence bool) syntheticPredecessorFixture {
	t.Helper()
	country, currentRel, prevRel, olderRel := "vn", "20990102_1", "20990101_1", "20981231"
	dumpSHA := strings.Repeat("d", 64)
	buildSHA := strings.Repeat("b", 64)
	recipe := retrieval.Recipe3()
	reportBytes := makeSyntheticReport(t, country, prevRel, recipe, nil)
	reportSHA := sha256BytesHex(reportBytes)

	var findingsBytes, identityBytes []byte
	var findingsSHA, identitySHA string
	if hasEvidence {
		if schema == 2 {
			findingsBytes = makeSyntheticSchema2Findings(t, prevRel, olderRel, dumpSHA, buildSHA, reportSHA)
		} else {
			findingsBytes = makeSyntheticSchema3Findings(t, mode, prevRel, olderRel, dumpSHA, buildSHA, reportSHA)
		}
		findingsSHA = sha256BytesHex(findingsBytes)
		identityBytes = makeSyntheticIdentity(t, prevRel, dumpSHA, buildSHA, reportSHA)
		identitySHA = sha256BytesHex(identityBytes)
	}
	rawRecipe, err := recipe.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var recipeVal any
	dec := json.NewDecoder(bytes.NewReader(rawRecipe))
	dec.UseNumber()
	if err = dec.Decode(&recipeVal); err != nil {
		t.Fatal(err)
	}
	manifestMap := map[string]any{
		"kind":                  "trachuan.corpus-release",
		"version":               json.Number("1"),
		"repository":            "dntmakers/trachuan",
		"commit":                strings.Repeat("1", 40),
		"country":               country,
		"rel":                   prevRel,
		"database":              "corpus_" + country + "_" + prevRel,
		"sequence":              json.Number("1"),
		"previous":              olderRel,
		"schema_version":        json.Number("8"),
		"heading_evidence":      map[string]any{"projection": json.Number("1"), "scan_sha256": strings.Repeat("a", 64), "exclusions_sha256": strings.Repeat("a", 64)},
		"dump":                  map[string]any{"object": country + "/" + prevRel + "/corpus.dump", "sha256": dumpSHA, "size": json.Number("1")},
		"report":                map[string]any{"sha256": reportSHA, "quality_pass": true},
		"build_artifact_sha256": buildSHA,
		"extensions":            map[string]any{"vector": "1.0", "ltree": "1.0"},
		"recipes": map[string]any{
			"dense":     map[string]any{"query_hash": strings.Repeat("2", 64)},
			"chunk":     map[string]any{"version": json.Number("1")},
			"lexical":   map[string]any{"version": json.Number("1")},
			"retrieval": recipeVal,
		},
	}
	if hasEvidence {
		manifestMap["evidence"] = map[string]any{
			"findings_sha256": findingsSHA,
			"identity_sha256": identitySHA,
			"changes_sha256":  strings.Repeat("c", 64),
		}
	}
	manifestBytes, err := json.Marshal(manifestMap)
	if err != nil {
		t.Fatal(err)
	}
	bundleBytes := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	res := &releaseverify.Result{
		Manifest:      releaseverify.Manifest(manifestMap),
		ManifestBytes: manifestBytes,
		BundleBytes:   bundleBytes,
		SHA256:        sha256BytesHex(manifestBytes),
	}
	return syntheticPredecessorFixture{
		country: country, currentRel: currentRel, prevRel: prevRel, olderRel: olderRel,
		dumpSHA: dumpSHA, buildSHA: buildSHA,
		reportBytes: reportBytes, reportSHA: reportSHA,
		findingsBytes: findingsBytes, findingsSHA: findingsSHA,
		identityBytes: identityBytes, identitySHA: identitySHA,
		bundleBytes: bundleBytes, manifestBytes: manifestBytes, result: res,
	}
}

func TestVerifySignedPredecessor_Schema2Schema3AbsenceAndNoPrevious(t *testing.T) {
	t.Run("schema 2", func(t *testing.T) {
		fx := makeSyntheticFixture(t, 2, "", true)
		validated, err := ValidateIdentityStream(bytes.NewReader(fx.identityBytes))
		if err != nil {
			t.Fatal(err)
		}
		got, err := VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, &validated)
		if err != nil {
			t.Fatalf("schema 2 failed: %v", err)
		}
		if !got.Verified() || got.FindingsSchema != 2 || got.Rel != fx.prevRel || !got.HasEvidence {
			t.Fatalf("got = %+v", got)
		}
		fp, err := got.FindingPredecessor()
		if err != nil || fp.Schema != 2 || len(fp.Findings) != 1 || fp.FindingsSHA256 != fx.findingsSHA {
			t.Fatalf("FindingPredecessor = %+v, err = %v", fp, err)
		}
	})
	for _, mode := range []string{"observe", "enforce"} {
		t.Run("schema 3 "+mode, func(t *testing.T) {
			fx := makeSyntheticFixture(t, 3, mode, true)
			validated, err := ValidateIdentityStream(bytes.NewReader(fx.identityBytes))
			if err != nil {
				t.Fatal(err)
			}
			got, err := VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, &validated)
			if err != nil {
				t.Fatalf("schema 3 %s failed: %v", mode, err)
			}
			fp, err := got.FindingPredecessor()
			if err != nil || fp.Schema != 3 || fp.Mode != mode || len(fp.Findings) != 1 {
				t.Fatalf("FindingPredecessor = %+v, err = %v", fp, err)
			}
		})
	}
	t.Run("signed absence", func(t *testing.T) {
		fx := makeSyntheticFixture(t, 2, "", false)
		got, err := VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, nil, nil)
		if err != nil {
			t.Fatalf("signed absence failed: %v", err)
		}
		if got.HasEvidence || got.FindingsSHA256 != "none" || got.IdentitySHA256 != "none" || got.Rel != fx.prevRel {
			t.Fatalf("got = %+v", got)
		}
		fp, err := got.FindingPredecessor()
		if err != nil || fp.Schema != 0 || fp.Release != fx.prevRel || fp.FindingsSHA256 != "none" || len(fp.Findings) != 0 {
			t.Fatalf("FindingPredecessor = %+v, err = %v", fp, err)
		}
		if _, err = VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, []byte("{}"), nil); err == nil {
			t.Fatal("accepted stray findings for signed absence")
		}
	})
	t.Run("no_previous and unverified stub", func(t *testing.T) {
		got, err := VerifyNoPreviousPredecessor("vn", "20990102_1")
		if err != nil || !got.Verified() || got.State != "no_previous" || got.Rel != "none" || got.Proof().Validate() != nil {
			t.Fatalf("got = %+v, err = %v", got, err)
		}
		fp, err := got.FindingPredecessor()
		if err != nil || fp.Schema != 0 || fp.Release != "none" || fp.FindingsSHA256 != "none" {
			t.Fatalf("FindingPredecessor = %+v, err = %v", fp, err)
		}
		var stub VerifiedPredecessor
		if _, err = stub.FindingPredecessor(); err == nil {
			t.Fatal("unverified stub entered finding review")
		}
		if _, err = stub.Predecessor(); err == nil {
			t.Fatal("unverified stub produced predecessor")
		}
	})
}

func TestVerifySignedPredecessor_Refusals(t *testing.T) {
	fx := makeSyntheticFixture(t, 2, "", true)
	validated, err := ValidateIdentityStream(bytes.NewReader(fx.identityBytes))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifySignedPredecessor(fx.result, "us", fx.currentRel, fx.reportBytes, fx.findingsBytes, &validated); err == nil {
		t.Fatal("accepted wrong country")
	}
	if _, err = VerifySignedPredecessor(fx.result, fx.country, fx.prevRel, fx.reportBytes, fx.findingsBytes, &validated); err == nil {
		t.Fatal("accepted non-preceding current rel")
	}
	if _, err = VerifySignedPredecessor(fx.result, fx.country, "20990102", fx.reportBytes, fx.findingsBytes, &validated); err == nil {
		t.Fatal("accepted bare current rel")
	}
	if _, err = VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, nil, &validated); err == nil {
		t.Fatal("accepted missing findings")
	}
	if _, err = VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, nil); err == nil {
		t.Fatal("accepted missing identity")
	}
	badIdentityBytes := makeSyntheticIdentity(t, fx.prevRel, strings.Repeat("0", 64), fx.buildSHA, fx.reportSHA)
	badValidated, err := ValidateIdentityStream(bytes.NewReader(badIdentityBytes))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, &badValidated); err == nil {
		t.Fatal("accepted mismatched identity bindings/digest")
	}
	// Retrieval recipe mismatch between signed manifest and report
	wrongRecipeReport := makeSyntheticReport(t, fx.country, fx.prevRel, retrieval.Recipe2(), nil)
	fxBadRecipe := makeSyntheticFixture(t, 2, "", false)
	fxBadRecipe.result.Manifest["report"] = map[string]any{"sha256": sha256BytesHex(wrongRecipeReport), "quality_pass": true}
	fxBadRecipe.result.ManifestBytes, err = json.Marshal(fxBadRecipe.result.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	fxBadRecipe.result.SHA256 = sha256BytesHex(fxBadRecipe.result.ManifestBytes)
	if _, err = VerifySignedPredecessor(fxBadRecipe.result, fx.country, fx.currentRel, wrongRecipeReport, nil, nil); err == nil {
		t.Fatal("accepted report with different retrieval recipe than signed manifest")
	}
}

func TestCheckSnapshotProofConsistency_Matrix(t *testing.T) {
	policy := &stage.GapPolicy{
		RegistrySHA256: detector.MigrationRegistryHash(),
		Migrations:     []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}},
	}
	noneProof, err := NoPreviousProof("vn")
	if err != nil {
		t.Fatal(err)
	}
	noneLock := stage.LockedPredecessor{ReportSHA256: "none", Release: "none", IdentitySHA256: "none"}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", stage.Snapshot{}); err != nil {
		t.Fatalf("legacy snapshot rejected: %v", err)
	}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", stage.Snapshot{PredecessorProof: &noneProof}); err == nil {
		t.Fatal("non-opted-in snapshot with predecessor_proof accepted")
	}
	validNone := stage.Snapshot{
		GapPolicy:         policy,
		PreviousReport:    &stage.PreviousReport{SHA256: "none"},
		PredecessorProof:  &noneProof,
		LockedPredecessor: &noneLock,
	}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", validNone); err != nil {
		t.Fatalf("valid no_previous snapshot rejected: %v", err)
	}
	badPath := validNone
	badPath.PreviousReport = &stage.PreviousReport{SHA256: "none", Path: "previous-report/x"}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", badPath); err == nil {
		t.Fatal("no_previous with path accepted")
	}
	badLock := validNone
	badLock.LockedPredecessor = &stage.LockedPredecessor{ReportSHA256: "none", Release: "20990101_1", IdentitySHA256: "none"}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", badLock); err == nil {
		t.Fatal("mismatched lock accepted")
	}
	h := strings.Repeat("a", 64)
	signedProof := stage.PredecessorProof{
		Version: 1, State: "signed", Country: "vn", Rel: "20990101_1",
		ReportSHA256: h, ManifestSHA256: h, BundleSHA256: h,
		FindingsSHA256: "none", IdentitySHA256: "none", ArtifactSHA256: h,
	}
	signedLock := stage.LockedPredecessor{ReportSHA256: h, Release: "20990101_1", IdentitySHA256: "none"}
	signedSnap := stage.Snapshot{
		GapPolicy:         policy,
		PreviousReport:    &stage.PreviousReport{SHA256: h, Path: "previous-report/" + h + "-" + PredecessorCapsuleRecipeHash()},
		PredecessorProof:  &signedProof,
		LockedPredecessor: &signedLock,
	}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", signedSnap); err != nil {
		t.Fatalf("valid signed snapshot rejected: %v", err)
	}
	wrongRecipePath := signedSnap
	wrongRecipePath.PreviousReport = &stage.PreviousReport{SHA256: h, Path: "previous-report/" + h + "-" + stage.RecipeHash("previous-report", "1")}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", wrongRecipePath); err == nil {
		t.Fatal("recipe-1 path accepted for opted-in signed snapshot")
	}
	traversalPath := signedSnap
	traversalPath.PreviousReport = &stage.PreviousReport{SHA256: h, Path: "previous-report/x/../" + h + "-" + PredecessorCapsuleRecipeHash()}
	if err = CheckSnapshotProofConsistency("vn", "20990102_1", traversalPath); err == nil {
		t.Fatal("path with raw parent traversal accepted for opted-in signed snapshot")
	}
}

func TestVerifySignedPredecessor_RejectsUnvalidatedIdentityStubAndHeaderOnlyProof(t *testing.T) {
	fx := makeSyntheticFixture(t, 2, "", true)
	var unvalidated ValidatedIdentity
	if _, err := VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, &unvalidated); err == nil {
		t.Fatal("accepted unvalidated zero ValidatedIdentity")
	}
	if err := CheckIdentityBindings(unvalidated, VerifiedManifest{Rel: fx.prevRel, DumpSHA256: fx.dumpSHA, BuildArtifactSHA256: fx.buildSHA, ReportSHA256: fx.reportSHA, IdentitySHA256: fx.identitySHA, HasEvidence: true}); err == nil {
		t.Fatal("CheckIdentityBindings accepted unvalidated identity")
	}
	// Stream helper validates full records and refuses a matching header followed by corrupt record bytes.
	corruptStream := append(bytes.Clone(fx.identityBytes), []byte(`{"type":"document","key":"vn:vbpl:2099001","absent":true}`+"\n")...)
	if _, err := VerifySignedPredecessorStream(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, bytes.NewReader(corruptStream)); err == nil {
		t.Fatal("accepted identity stream with duplicate trailing record")
	}
	// Valid stream succeeds and produces a sealed VerifiedPredecessor matching ValidateIdentityStream.
	got, err := VerifySignedPredecessorStream(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, bytes.NewReader(fx.identityBytes))
	if err != nil || !got.Verified() || got.IdentitySHA256 != fx.identitySHA {
		t.Fatalf("VerifySignedPredecessorStream = %+v, err = %v", got, err)
	}
	// Signed absence rejects non-nil identity stream.
	fxAbs := makeSyntheticFixture(t, 2, "", false)
	if _, err = VerifySignedPredecessorStream(fxAbs.result, fxAbs.country, fxAbs.currentRel, fxAbs.reportBytes, nil, bytes.NewReader(fx.identityBytes)); err == nil {
		t.Fatal("signed absence accepted identity stream")
	}
}

func TestLoadVerifiedPredecessor_ReplayAndTampering(t *testing.T) {
	policy := &stage.GapPolicy{
		RegistrySHA256: detector.MigrationRegistryHash(),
		Migrations:     []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}},
	}
	for _, tc := range []struct {
		name        string
		schema      int
		hasEvidence bool
	}{
		{"schema2", 2, true},
		{"schema3", 3, true},
		{"signed_absence", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := makeSyntheticFixture(t, tc.schema, "observe", tc.hasEvidence)
			var validated *ValidatedIdentity
			if tc.hasEvidence {
				v, err := ValidateIdentityStream(bytes.NewReader(fx.identityBytes))
				if err != nil {
					t.Fatal(err)
				}
				validated = &v
			}
			verified, err := VerifySignedPredecessor(fx.result, fx.country, fx.currentRel, fx.reportBytes, fx.findingsBytes, validated)
			if err != nil {
				t.Fatal(err)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			store := artifact.Store{Root: root}
			pub, err := store.PublishContent(context.Background(), "previous-report", PredecessorCapsuleRecipeHash(), func(dir string) error {
				if writeErr := os.WriteFile(filepath.Join(dir, stage.PreviousReportFile), fx.reportBytes, 0600); writeErr != nil {
					return writeErr
				}
				if writeErr := os.WriteFile(filepath.Join(dir, PredecessorManifestFile), fx.manifestBytes, 0600); writeErr != nil {
					return writeErr
				}
				if writeErr := os.WriteFile(filepath.Join(dir, PredecessorBundleFile), fx.bundleBytes, 0600); writeErr != nil {
					return writeErr
				}
				if tc.hasEvidence {
					if writeErr := os.WriteFile(filepath.Join(dir, PredecessorFindingsFile), fx.findingsBytes, 0600); writeErr != nil {
						return writeErr
					}
					if writeErr := os.WriteFile(filepath.Join(dir, PredecessorIdentityFile), fx.identityBytes, 0600); writeErr != nil {
						return writeErr
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if pub.SHA256 != verified.ArtifactSHA256 {
				t.Fatalf("published artifact hash %s != computed %s", pub.SHA256, verified.ArtifactSHA256)
			}
			proof := verified.Proof()
			lock := verified.LockedPredecessor()
			run := stage.Run{
				Country: fx.country,
				Rel:     fx.currentRel,
				Snapshot: stage.Snapshot{
					GapPolicy:         policy,
					PreviousReport:    &stage.PreviousReport{SHA256: verified.ReportSHA256, Path: pub.Path},
					PredecessorProof:  &proof,
					LockedPredecessor: &lock,
				},
			}
			loaded, err := LoadVerifiedPredecessor(context.Background(), store, run)
			if err != nil {
				t.Fatalf("LoadVerifiedPredecessor failed: %v", err)
			}
			if !loaded.Verified() || loaded.Proof() != proof || loaded.HasEvidence != tc.hasEvidence {
				t.Fatalf("loaded = %+v", loaded)
			}
			if tc.hasEvidence && loaded.IdentityPath != filepath.Join(store.Abs(pub.Path), PredecessorIdentityFile) {
				t.Fatalf("IdentityPath = %q", loaded.IdentityPath)
			}
			// Mutate each non-report member while keeping report.json intact: replay must refuse!
			targets := []string{PredecessorManifestFile, PredecessorBundleFile, "MANIFEST.sha256"}
			if tc.hasEvidence {
				targets = append(targets, PredecessorFindingsFile, PredecessorIdentityFile)
			}
			for _, member := range targets {
				t.Run("tamper_"+member, func(t *testing.T) {
					memberPath := filepath.Join(store.Abs(pub.Path), member)
					orig, readErr := os.ReadFile(memberPath)
					if readErr != nil {
						t.Fatal(readErr)
					}
					defer func() { _ = os.WriteFile(memberPath, orig, 0600) }()
					if writeErr := os.WriteFile(memberPath, append(bytes.Clone(orig), ' '), 0600); writeErr != nil {
						t.Fatal(writeErr)
					}
					if _, replayErr := LoadVerifiedPredecessor(context.Background(), store, run); replayErr == nil {
						t.Fatalf("tampered %s accepted with report unchanged", member)
					}
				})
			}
		})
	}
}

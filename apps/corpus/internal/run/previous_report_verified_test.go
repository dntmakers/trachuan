package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
	"golang.org/x/sys/unix"
)

func TestClassifyPredecessorDecision_Matrix(t *testing.T) {
	cases := []struct {
		name     string
		optedIn  bool
		existing bool
		choice   ReportChoice
		want     PredecessorDecisionAction
		wantErr  bool
	}{
		{"legacy no flags existing", false, true, ReportChoice{}, ActionLegacy, false},
		{"legacy report only", false, false, ReportChoice{Path: "r.json"}, ActionLegacy, false},
		{"legacy rejects release dir", false, false, ReportChoice{Path: "r.json", ReleaseDir: "dir"}, 0, true},
		{"legacy resume rejects release dir", false, true, ReportChoice{Path: "r.json", ReleaseDir: "dir"}, 0, true},
		{"optin new signed", true, false, ReportChoice{Path: "r.json", ReleaseDir: "dir"}, ActionNewSigned, false},
		{"optin new no_previous", true, false, ReportChoice{None: true}, ActionNewNoPrevious, false},
		{"optin new no flags", true, false, ReportChoice{}, 0, true},
		{"optin new report only", true, false, ReportChoice{Path: "r.json"}, 0, true},
		{"optin new dir only", true, false, ReportChoice{ReleaseDir: "dir"}, 0, true},
		{"optin new signed plus none", true, false, ReportChoice{Path: "r.json", ReleaseDir: "dir", None: true}, 0, true},
		{"optin resume no flags", true, true, ReportChoice{}, ActionResumeVerifyCommitted, false},
		{"optin resume both signed flags", true, true, ReportChoice{Path: "r.json", ReleaseDir: "dir"}, ActionResumeReverifySigned, false},
		{"optin resume no_previous", true, true, ReportChoice{None: true}, ActionResumeVerifyNoPrevious, false},
		{"optin resume report only", true, true, ReportChoice{Path: "r.json"}, 0, true},
		{"optin resume dir only", true, true, ReportChoice{ReleaseDir: "dir"}, 0, true},
		{"optin resume signed plus none", true, true, ReportChoice{Path: "r.json", ReleaseDir: "dir", None: true}, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ClassifyPredecessorDecision(tc.optedIn, tc.existing, tc.choice)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if !tc.wantErr && got != tc.want {
				t.Fatalf("action = %v, want %v", got, tc.want)
			}
		})
	}
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type syntheticReleaseDir struct {
	reportPath    string
	releaseDir    string
	reportBytes   []byte
	manifestBytes []byte
	bundleBytes   []byte
	findingsBytes []byte
	identityBytes []byte
	manifestMap   releaseverify.Manifest
}

func writeSyntheticReleaseDir(t *testing.T, hasEvidence bool, schema int) syntheticReleaseDir {
	t.Helper()
	root := realTempDir(t)
	releaseDir := filepath.Join(root, "release")
	if err := os.Mkdir(releaseDir, 0700); err != nil {
		t.Fatal(err)
	}
	country, prevRel, olderRel := "vn", "20990101_1", "20981231"
	dumpSHA := strings.Repeat("d", 64)
	buildSHA := strings.Repeat("b", 64)
	recipe := retrieval.Recipe3()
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
	reportObj := map[string]any{
		"version":          4,
		"scorer":           "agent-eval/6",
		"status":           "complete",
		"country":          country,
		"rel":              prevRel,
		"retrieval_recipe": recipeVal,
		"recipes":          map[string]string{"retrieval": recipe.Hash()},
	}
	reportBytes, err := json.Marshal(reportObj)
	if err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(root, "report.json")
	if err = os.WriteFile(reportPath, reportBytes, 0600); err != nil {
		t.Fatal(err)
	}
	reportSHA := shaHex(reportBytes)

	var findingsBytes, identityBytes []byte
	if hasEvidence {
		if schema == 2 {
			findingsObj := map[string]any{
				"schema": 2,
				"bindings": map[string]any{
					"rel":                         prevRel,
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
					"unmatched_operative_claim":         map[string]any{"complete": true, "severity": "review", "observed": 0, "not_observable": 0, "excluded": 0},
					"waived_document_without_relations": map[string]any{"complete": true, "severity": "info", "observed": 0, "not_observable": 0, "excluded": 0},
				},
				"findings":  []any{},
				"new":       []string{},
				"gone":      []string{},
				"carried":   []string{},
				"unmatched": []any{},
			}
			findingsBytes, err = json.Marshal(findingsObj)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			regSHA, recSHA, pinErr := detector.GapProfilePins("observe")
			if pinErr != nil {
				t.Fatal(pinErr)
			}
			specs, specErr := detector.CheckedGapProfile("observe", regSHA, recSHA)
			if specErr != nil {
				t.Fatal(specErr)
			}
			detMap := map[string]any{}
			for _, spec := range specs {
				detMap[spec.ID] = map[string]any{"complete": true, "severity": string(spec.Severity), "observed": 0, "not_observable": 0, "excluded": 0}
			}
			emptyInvHash := "sha256:" + shaHex([]byte("[]"))
			findingsObj := map[string]any{
				"schema": 3,
				"gap_policy": map[string]any{
					"registry_sha256": detector.MigrationRegistryHash(),
					"migrations":      []any{map[string]any{"name": "knowledge-stale/1", "kind": "knowledge_stale", "mode": "observe"}},
				},
				"bindings": map[string]any{
					"rel":                         prevRel,
					"dump_sha256":                 "sha256:" + dumpSHA,
					"build_artifact_sha256":       "sha256:" + buildSHA,
					"report_sha256":               "sha256:" + reportSHA,
					"detector_registry_sha256":    "sha256:" + regSHA,
					"evidence_recipe_sha256":      "sha256:" + recSHA,
					"stage_gaps_sha256":           emptyInvHash,
					"predecessor_rel":             olderRel,
					"predecessor_findings_sha256": "none",
				},
				"detectors":  detMap,
				"findings":   []any{},
				"new":        []string{},
				"gone":       []string{},
				"carried":    []string{},
				"unmatched":  []any{},
				"stage_gaps": []any{},
			}
			findingsBytes, err = json.Marshal(findingsObj)
			if err != nil {
				t.Fatal(err)
			}
		}
		header := releasechange.IdentityHeader{
			Schema: 1,
			Bindings: releasechange.IdentityBindings{
				Rel:                 prevRel,
				DumpSHA256:          "sha256:" + dumpSHA,
				BuildArtifactSHA256: "sha256:" + buildSHA,
				ReportSHA256:        "sha256:" + reportSHA,
			},
		}
		hBytes, marshalErr := json.Marshal(header)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		identityBytes = append(hBytes, '\n')
		if err = os.WriteFile(filepath.Join(releaseDir, "findings.json"), findingsBytes, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(releaseDir, "identity.jsonl"), identityBytes, 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifestMap := releaseverify.Manifest{
		"kind":                  "trachuan.corpus-release",
		"version":               json.Number("1"),
		"repository":            "dntmakers/trachuan",
		"commit":                strings.Repeat("1", 40),
		"country":               country,
		"rel":                   prevRel,
		"database":              "corpus_" + country + "_" + prevRel,
		"sequence":              json.Number("1"),
		"previous":              olderRel,
		"schema_version":        json.Number("9"),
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
			"findings_sha256": shaHex(findingsBytes),
			"identity_sha256": shaHex(identityBytes),
			"changes_sha256":  strings.Repeat("c", 64),
		}
	}
	manifestBytes, err := json.Marshal(manifestMap)
	if err != nil {
		t.Fatal(err)
	}
	bundleBytes := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","verificationMaterial":{}}`)
	if err = os.WriteFile(filepath.Join(releaseDir, "manifest.json"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(releaseDir, "manifest.sigstore.json"), bundleBytes, 0600); err != nil {
		t.Fatal(err)
	}
	return syntheticReleaseDir{
		reportPath: reportPath, releaseDir: releaseDir,
		reportBytes: reportBytes, manifestBytes: manifestBytes, bundleBytes: bundleBytes,
		findingsBytes: findingsBytes, identityBytes: identityBytes, manifestMap: manifestMap,
	}
}

func syntheticVerifier(expected releaseverify.Manifest, calls *int) ReleaseVerifier {
	return func(_ context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error) {
		if calls != nil {
			*calls++
		}
		if kind != releaseverify.Law || expected["country"] != country || expected["rel"] != rel {
			return nil, errors.New("signature verification identity mismatch")
		}
		return &releaseverify.Result{
			Manifest:      expected,
			ManifestBytes: bytes.Clone(manifest),
			BundleBytes:   bytes.Clone(bundle),
			SHA256:        shaHex(manifest),
		}, nil
	}
}

func optInPolicy() *stage.GapPolicy {
	return &stage.GapPolicy{
		RegistrySHA256: detector.MigrationRegistryHash(),
		Migrations:     []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}},
	}
}

func TestOptInAdmission_SignedFreezeResumeAndBundleChange(t *testing.T) {
	for _, tc := range []struct {
		name        string
		hasEvidence bool
		schema      int
	}{
		{"schema2", true, 2},
		{"schema3", true, 3},
		{"signed_absence", false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := writeSyntheticReleaseDir(t, tc.hasEvidence, tc.schema)
			// Add unrelated dump/logs and (for signed absence) stray sidecars to prove they are ignored!
			if err := os.WriteFile(filepath.Join(fx.releaseDir, "corpus.dump"), []byte("unrelated dump"), 0600); err != nil {
				t.Fatal(err)
			}
			if !tc.hasEvidence {
				if err := os.WriteFile(filepath.Join(fx.releaseDir, "findings.json"), []byte("not-json-stray"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(fx.releaseDir, "identity.jsonl"), []byte("not-json-stray"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			store := artifact.Store{Root: realTempDir(t)}
			verifyCalls := 0
			d := Deps{
				Artifacts:      store,
				GapPolicy:      optInPolicy(),
				VerifyRelease:  syntheticVerifier(fx.manifestMap, &verifyCalls),
				CheckDiskSpace: func(string, uint64) error { return nil },
			}
			choice := ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
			prepared, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", choice)
			if err != nil {
				t.Fatalf("prepareSignedPredecessor failed: %v", err)
			}
			defer prepared.Cleanup()
			if verifyCalls != 1 {
				t.Fatalf("verifyCalls = %d, want 1", verifyCalls)
			}
			snap := stage.Snapshot{
				SourceList: json.RawMessage(`{"vbpl":{"selection_version":1}}`),
				GapPolicy:  optInPolicy(),
			}
			err = decideOptedIn(context.Background(), optInDecisionInput{
				Action: ActionNewSigned, Country: "vn", Rel: "20990102_1",
				Snapshot: &snap, Artifacts: store, Prepared: prepared, CheckDiskSpace: d.CheckDiskSpace,
			})
			if err != nil {
				t.Fatalf("decideOptedIn new signed failed: %v", err)
			}
			if snap.PredecessorProof == nil || snap.PreviousReport == nil || snap.LockedPredecessor == nil {
				t.Fatalf("snapshot missing proof/decision/lock: %+v", snap)
			}
			// Resume with no flags: must NOT invoke verifier and must verify capsule offline!
			err = decideOptedIn(context.Background(), optInDecisionInput{
				Action: ActionResumeVerifyCommitted, Country: "vn", Rel: "20990102_1",
				Snapshot: &snap, Artifacts: store,
			})
			if err != nil {
				t.Fatalf("resume no-flags failed: %v", err)
			}
			if verifyCalls != 1 {
				t.Fatalf("resume without flags called verifier (%d)", verifyCalls)
			}
			// Resume with identical signed flags: idempotent!
			preparedAgain, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", choice)
			if err != nil {
				t.Fatal(err)
			}
			defer preparedAgain.Cleanup()
			err = decideOptedIn(context.Background(), optInDecisionInput{
				Action: ActionResumeReverifySigned, Country: "vn", Rel: "20990102_1",
				Snapshot: &snap, Artifacts: store, Prepared: preparedAgain,
			})
			if err != nil {
				t.Fatalf("idempotent resume failed: %v", err)
			}
			// Resume with changed bundle (same report): MUST REFUSE!
			if err = os.WriteFile(filepath.Join(fx.releaseDir, "manifest.sigstore.json"), []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","other":true}`), 0600); err != nil {
				t.Fatal(err)
			}
			preparedDiffBundle, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", choice)
			if err != nil {
				t.Fatal(err)
			}
			defer preparedDiffBundle.Cleanup()
			err = decideOptedIn(context.Background(), optInDecisionInput{
				Action: ActionResumeReverifySigned, Country: "vn", Rel: "20990102_1",
				Snapshot: &snap, Artifacts: store, Prepared: preparedDiffBundle,
			})
			if err == nil {
				t.Fatal("accepted resume with changed bundle and same report")
			}
			// Resume with --no-previous-report against signed run: MUST REFUSE!
			err = decideOptedIn(context.Background(), optInDecisionInput{
				Action: ActionResumeVerifyNoPrevious, Country: "vn", Rel: "20990102_1",
				Snapshot: &snap, Artifacts: store,
			})
			if err == nil {
				t.Fatal("accepted --no-previous-report resume on signed run")
			}
		})
	}
}

func TestOptInAdmission_NoPreviousAndRefusals(t *testing.T) {
	store := artifact.Store{Root: realTempDir(t)}
	snap := stage.Snapshot{
		SourceList: json.RawMessage(`{"vbpl":{"selection_version":1}}`),
		GapPolicy:  optInPolicy(),
	}
	err := decideOptedIn(context.Background(), optInDecisionInput{
		Action: ActionNewNoPrevious, Country: "vn", Rel: "20990102_1",
		Snapshot: &snap, Artifacts: store,
	})
	if err != nil {
		t.Fatalf("new no_previous failed: %v", err)
	}
	if snap.PredecessorProof == nil || snap.PredecessorProof.State != "no_previous" || snap.PreviousReport.Path != "" || snap.LockedPredecessor.Release != "none" {
		t.Fatalf("unexpected no_previous snapshot: %+v", snap)
	}
	if err = decideOptedIn(context.Background(), optInDecisionInput{
		Action: ActionResumeVerifyNoPrevious, Country: "vn", Rel: "20990102_1",
		Snapshot: &snap, Artifacts: store,
	}); err != nil {
		t.Fatalf("resume no_previous failed: %v", err)
	}
	// Missing proof on resumed opted-in run must refuse!
	broken := snap
	broken.PredecessorProof = nil
	if err = decideOptedIn(context.Background(), optInDecisionInput{
		Action: ActionResumeVerifyCommitted, Country: "vn", Rel: "20990102_1",
		Snapshot: &broken, Artifacts: store,
	}); err == nil {
		t.Fatal("accepted opted-in resume missing predecessor_proof")
	}
}

func TestPrepareSignedPredecessor_RejectsSymlinkFIFOAndDiskSpace(t *testing.T) {
	t.Run("symlink member", func(t *testing.T) {
		fx := writeSyntheticReleaseDir(t, true, 2)
		target := filepath.Join(fx.releaseDir, "findings.json")
		other := filepath.Join(fx.releaseDir, "real_findings.json")
		if err := os.Rename(target, other); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, target); err != nil {
			t.Fatal(err)
		}
		d := Deps{Artifacts: artifact.Store{Root: realTempDir(t)}, VerifyRelease: syntheticVerifier(fx.manifestMap, nil), CheckDiskSpace: func(string, uint64) error { return nil }}
		if _, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}); err == nil {
			t.Fatal("accepted symlink findings.json")
		}
	})
	t.Run("fifo member does not block", func(t *testing.T) {
		fx := writeSyntheticReleaseDir(t, true, 2)
		target := filepath.Join(fx.releaseDir, "manifest.sigstore.json")
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mkfifo(target, 0600); err != nil {
			t.Fatal(err)
		}
		d := Deps{Artifacts: artifact.Store{Root: realTempDir(t)}, VerifyRelease: syntheticVerifier(fx.manifestMap, nil), CheckDiskSpace: func(string, uint64) error { return nil }}
		if _, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}); err == nil {
			t.Fatal("accepted FIFO bundle")
		}
	})
	t.Run("insufficient disk space", func(t *testing.T) {
		fx := writeSyntheticReleaseDir(t, true, 2)
		d := Deps{
			Artifacts:      artifact.Store{Root: realTempDir(t)},
			VerifyRelease:  syntheticVerifier(fx.manifestMap, nil),
			CheckDiskSpace: func(string, uint64) error { return errors.New("insufficient free disk") },
		}
		if _, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}); err == nil || !strings.Contains(err.Error(), "disk") {
			t.Fatalf("err = %v, want disk error", err)
		}
	})
	t.Run("verifier failure leaves no staging or artifacts", func(t *testing.T) {
		fx := writeSyntheticReleaseDir(t, true, 2)
		root := realTempDir(t)
		d := Deps{
			Artifacts: artifact.Store{Root: root},
			VerifyRelease: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
				return nil, errors.New("bad signature")
			},
			CheckDiskSpace: func(string, uint64) error { return nil },
		}
		if _, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}); err == nil {
			t.Fatal("accepted verifier failure")
		}
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
			t.Fatalf("verifier failure wrote artifacts: %v %v", entries, err)
		}
	})
	t.Run("oversize manifest refused", func(t *testing.T) {
		fx := writeSyntheticReleaseDir(t, false, 2)
		if err := os.WriteFile(filepath.Join(fx.releaseDir, "manifest.json"), bytes.Repeat([]byte("a"), releasechange.ManifestSizeLimit+1), 0600); err != nil {
			t.Fatal(err)
		}
		d := Deps{Artifacts: artifact.Store{Root: realTempDir(t)}, VerifyRelease: syntheticVerifier(fx.manifestMap, nil), CheckDiskSpace: func(string, uint64) error { return nil }}
		if _, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}); err == nil || !strings.Contains(err.Error(), "limit") {
			t.Fatalf("err = %v, want limit error", err)
		}
	})
}

func TestOptInAdmission_FreezeDoesNotReopenCallerFilesAndAdoptsSafely(t *testing.T) {
	fx := writeSyntheticReleaseDir(t, true, 2)
	store := artifact.Store{Root: realTempDir(t)}
	d := Deps{
		Artifacts:      store,
		GapPolicy:      optInPolicy(),
		VerifyRelease:  syntheticVerifier(fx.manifestMap, nil),
		CheckDiskSpace: func(string, uint64) error { return nil },
	}
	choice := ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
	prepared, err := prepareSignedPredecessor(context.Background(), d, "vn", "20990102_1", choice)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Cleanup()
	// Delete caller files after verification: freeze must use only verified/staged bytes.
	if err = os.RemoveAll(fx.releaseDir); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(fx.reportPath); err != nil {
		t.Fatal(err)
	}
	// Simulate crash before commit by pre-publishing the capsule once, then running decideOptedIn.
	if _, err = freezeSignedPredecessor(context.Background(), store, d.CheckDiskSpace, prepared); err != nil {
		t.Fatal(err)
	}
	snap := stage.Snapshot{
		SourceList: json.RawMessage(`{"vbpl":{"selection_version":1}}`),
		GapPolicy:  optInPolicy(),
	}
	if err = decideOptedIn(context.Background(), optInDecisionInput{
		Action: ActionNewSigned, Country: "vn", Rel: "20990102_1",
		Snapshot: &snap, Artifacts: store, Prepared: prepared, CheckDiskSpace: d.CheckDiskSpace,
	}); err != nil {
		t.Fatalf("adoption after crash before commit failed: %v", err)
	}
	// Mutate a non-report member on disk and verify both resume paths refuse.
	memberPath := filepath.Join(store.Abs(snap.PreviousReport.Path), releasechange.PredecessorBundleFile)
	if err = os.WriteFile(memberPath, []byte(`{"tampered":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = decideOptedIn(context.Background(), optInDecisionInput{
		Action: ActionResumeVerifyCommitted, Country: "vn", Rel: "20990102_1",
		Snapshot: &snap, Artifacts: store,
	}); err == nil {
		t.Fatal("resume accepted tampered capsule")
	}
	if err = decideOptedIn(context.Background(), optInDecisionInput{
		Action: ActionResumeReverifySigned, Country: "vn", Rel: "20990102_1",
		Snapshot: &snap, Artifacts: store, Prepared: prepared,
	}); err == nil {
		t.Fatal("reverify resume accepted tampered capsule")
	}
}

func TestDecide_LegacyRefusesReleaseDirAndProof(t *testing.T) {
	path, _ := previousReportFile(t, nil)
	snap := stage.Snapshot{}
	if _, err := decide(context.Background(), decideInput(t, ReportChoice{Path: path, ReleaseDir: "/tmp/dir"}, false, &snap)); err == nil || !strings.Contains(err.Error(), "--previous-release-dir") {
		t.Fatalf("err = %v", err)
	}
	proof, err := releasechange.NoPreviousProof("vn")
	if err != nil {
		t.Fatal(err)
	}
	snap = stage.Snapshot{PredecessorProof: &proof}
	if _, err = decide(context.Background(), decideInput(t, ReportChoice{None: true}, true, &snap)); err == nil || !strings.Contains(err.Error(), "predecessor proof") {
		t.Fatalf("err = %v", err)
	}
}

func TestReadFileNoFollowBounded_RejectsRawParentTraversal(t *testing.T) {
	root := realTempDir(t)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(root, "report.json")
	if err := os.WriteFile(reportPath, []byte(`{"ok":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	// Symlink directory + ".." would be collapsed by filepath.Dir before openat if not rejected on raw components.
	link := filepath.Join(root, "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	for name, rawPath := range map[string]string{
		"parent after dir":     sub + "/../report.json",
		"parent after symlink": link + "/../report.json",
		"trailing slash":       reportPath + "/",
		"relative parent":      "../report.json",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readFileNoFollowBounded(context.Background(), rawPath, 1024); err == nil {
				t.Fatalf("accepted raw path %q", rawPath)
			}
		})
	}
	if data, err := readFileNoFollowBounded(context.Background(), reportPath, 1024); err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("valid report path failed: data=%q err=%v", data, err)
	}
}

type cancelOnSecondRead struct {
	chunks [][]byte
	idx    int
	cancel context.CancelFunc
}

func (r *cancelOnSecondRead) Read(p []byte) (int, error) {
	if r.idx >= len(r.chunks) {
		return 0, io.EOF
	}
	if r.idx == 1 && r.cancel != nil {
		r.cancel()
	}
	n := copy(p, r.chunks[r.idx])
	r.idx++
	return n, nil
}

func TestPredecessorIO_HonorsMidStreamCancellationWithoutLeftoverStaging(t *testing.T) {
	t.Run("bounded read cancels mid-stream", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		src := &cancelOnSecondRead{chunks: [][]byte{[]byte("first"), []byte("second")}, cancel: cancel}
		if _, err := readBoundedReader(ctx, src, "report.json", 1024); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
	t.Run("identity staging cancels mid-stream and removes staging", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stageRoot := realTempDir(t)
		h := strings.Repeat("a", 64)
		header := `{"schema":1,"bindings":{"rel":"20990101_1","dump_sha256":"sha256:` + h + `","build_artifact_sha256":"sha256:` + h + `","report_sha256":"sha256:` + h + `"}}` + "\n"
		doc := `{"type":"document","key":"vn:vbpl:1","absent":true}` + "\n"
		src := &cancelOnSecondRead{chunks: [][]byte{[]byte(header), []byte(doc)}, cancel: cancel}
		if _, _, _, err := stageIdentityReader(ctx, src, stageRoot); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if entries, err := os.ReadDir(stageRoot); err != nil || len(entries) != 0 {
			t.Fatalf("leftover staging entries after cancel: %v, err=%v", entries, err)
		}
	})
	t.Run("staged copy cancels mid-stream and leaves no target file", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		dstDir := realTempDir(t)
		dst := filepath.Join(dstDir, "identity.jsonl")
		payload := []byte("chunk1chunk2")
		src := &cancelOnSecondRead{chunks: [][]byte{[]byte("chunk1"), []byte("chunk2")}, cancel: cancel}
		if err := copyVerifiedReader(ctx, src, dst, shaHex(payload), 1024); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			t.Fatalf("canceled copy left destination file: %v", err)
		}
	})
	t.Run("prepareSignedPredecessor rejects canceled context before exposure", func(t *testing.T) {
		fx := writeSyntheticReleaseDir(t, true, 2)
		root := realTempDir(t)
		ctx, cancel := context.WithCancel(context.Background())
		d := Deps{
			Artifacts: artifact.Store{Root: root},
			VerifyRelease: func(c context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error) {
				res, err := syntheticVerifier(fx.manifestMap, nil)(c, kind, country, rel, manifest, bundle)
				cancel()
				return res, err
			},
			CheckDiskSpace: func(string, uint64) error { return nil },
		}
		if _, err := prepareSignedPredecessor(ctx, d, "vn", "20990102_1", ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
			t.Fatalf("canceled prepare left files in artifact root: %v, err=%v", entries, err)
		}
	})
}

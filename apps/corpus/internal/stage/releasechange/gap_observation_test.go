package releasechange

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestSharedHistoricalPredecessorRawVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/historical-raw-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest struct {
			Rel                 string `json:"rel"`
			Previous            string `json:"previous"`
			BuildArtifactSHA256 string `json:"build_artifact_sha256"`
			Dump                struct {
				SHA256 string `json:"sha256"`
			} `json:"dump"`
			Report struct {
				SHA256 string `json:"sha256"`
			} `json:"report"`
		} `json:"manifest"`
		CurrentRel string `json:"current_rel"`
		Cases      []struct {
			Name, Payload string
			Accept        bool
		} `json:"cases"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	binding := HistoricalFindingBindings{Release: fixture.Manifest.Rel, PreviousRelease: fixture.Manifest.Previous, CurrentRelease: fixture.CurrentRel,
		DumpSHA256: fixture.Manifest.Dump.SHA256, BuildArtifactSHA256: fixture.Manifest.BuildArtifactSHA256, ReportSHA256: fixture.Manifest.Report.SHA256}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			_, err := ValidateHistoricalPredecessorWire([]byte(tc.Payload), binding)
			if (err == nil) != tc.Accept {
				t.Fatalf("error %v, want accept %v", err, tc.Accept)
			}
		})
	}
}

func TestSharedNumericPreflightVectors(t *testing.T) {
	fixtureData, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/numeric-preflight-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Token string
		Wire, Count bool
	}
	if err = json.Unmarshal(fixtureData, &cases); err != nil {
		t.Fatal(err)
	}
	rawData, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/finding-raw-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var rawCases []struct{ Payload string }
	if err = json.Unmarshal(rawData, &rawCases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			preflightErr := PreflightOptInProofJSON([]byte("[" + tc.Token + "]"))
			if (preflightErr == nil) != tc.Wire {
				t.Fatalf("preflight error %v, want %v", preflightErr, tc.Wire)
			}
			payload := strings.Replace(rawCases[0].Payload, `"observed":0`, `"observed":`+tc.Token, 1)
			_, decodeErr := DecodeFindingReview([]byte(payload))
			if (decodeErr == nil) != tc.Count {
				t.Fatalf("decode error %v, want %v", decodeErr, tc.Count)
			}
		})
	}
}

func TestSharedFindingRawVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/finding-raw-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Payload string
		Accept        bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			_, err := DecodeFindingReview([]byte(tc.Payload))
			if (err == nil) != tc.Accept {
				t.Fatalf("error %v, want accept %v", err, tc.Accept)
			}
		})
	}
}

func TestKAndVUseSameVerifiedPredecessor(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/finding-review-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Findings    FindingsFile
		Predecessor VerifiedFindingPredecessor
		Decisions   []ReviewDecision
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	first := cases[0]
	first.Findings.StageGaps = []StageGap{}
	if err = VerifyFindingReview(first.Findings, first.Predecessor, first.Decisions); err != nil {
		t.Fatal(err)
	}
	if err = VerifyKnowledgeStaleCoverage([]byte("[]"), first.Findings, first.Predecessor); err != nil {
		t.Fatal(err)
	}
}

func TestSharedReviewNumericAndReleaseVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/predecessor-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Ordinals [][]json.RawMessage `json:"ordinals"`
		Releases [][]json.RawMessage `json:"releases"`
		Order    [][]json.RawMessage `json:"order"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, row := range fixture.Ordinals {
		var value string
		var claim, ocr bool
		validString := json.Unmarshal(row[0], &value) == nil && string(row[0]) != "null"
		if err = json.Unmarshal(row[1], &claim); err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(row[2], &ocr); err != nil {
			t.Fatal(err)
		}
		if got := validString && boundedSubjectOrdinal(value, 0); got != claim {
			t.Errorf("claim ordinal %s: %v, want %v", row[0], got, claim)
		}
		if got := validString && boundedSubjectOrdinal(value, 1); got != ocr {
			t.Errorf("OCR ordinal %s: %v, want %v", row[0], got, ocr)
		}
	}
	for _, row := range fixture.Releases {
		var value string
		var allowed bool
		validString := json.Unmarshal(row[0], &value) == nil && string(row[0]) != "null"
		if err = json.Unmarshal(row[1], &allowed); err != nil {
			t.Fatal(err)
		}
		_, _, parseErr := releaseOrder(value)
		if got := validString && parseErr == nil; got != allowed {
			t.Errorf("release %s: %v, want %v", row[0], got, allowed)
		}
	}
	for _, row := range fixture.Order {
		var left, right string
		var expected int
		if err = json.Unmarshal(row[0], &left); err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(row[1], &right); err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(row[2], &expected); err != nil {
			t.Fatal(err)
		}
		got, compareErr := compareFindingReleases(left, right)
		if compareErr != nil || got != expected {
			t.Errorf("compare %s %s: %d, error %v", left, right, got, compareErr)
		}
	}
	left := "20990101_" + strings.Repeat("9", 5000)
	right := "20990101_1" + strings.Repeat("0", 5000)
	if got, compareErr := compareFindingReleases(left, right); compareErr != nil || got != -1 {
		t.Fatalf("long suffix comparison: %d, %v", got, compareErr)
	}
}

func TestSharedFindingReviewVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/finding-review-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name        string
		Findings    FindingsFile
		Predecessor VerifiedFindingPredecessor
		Decisions   []ReviewDecision
		Accept      bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			err := VerifyFindingReview(tc.Findings, tc.Predecessor, tc.Decisions)
			if (err == nil) != tc.Accept {
				t.Fatalf("error %v, want accept %v", err, tc.Accept)
			}
		})
	}
}

func TestSharedGapKinds(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/gap-kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	if err = json.Unmarshal(data, &expected); err != nil {
		t.Fatal(err)
	}
	actual := []string{}
	for _, spec := range detector.All() {
		if spec.Subject == detector.SubjectStageItem {
			actual = append(actual, spec.ID)
		}
	}
	if !slices.Equal(actual, expected) {
		t.Fatalf("Go gap registry differs from shared Python fixture: got %v, want %v", actual, expected)
	}
}

func TestSharedKnowledgeCoverageVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/knowledge-coverage-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name        string
		Records     json.RawMessage
		Findings    FindingsFile
		Predecessor []Finding
		Accept      bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			err := VerifyKnowledgeStaleCoverage(tc.Records, tc.Findings, VerifiedPredecessorFindings{Findings: tc.Predecessor})
			if (err == nil) != tc.Accept {
				t.Fatalf("error %v, want accept %v", err, tc.Accept)
			}
		})
	}
}

func TestSharedStaleReasonVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/stale-reason-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name           string
			Entry, State   json.RawMessage
			ExpectedReason string `json:"expected_reason"`
			Row            []string
			Accept         bool
		}
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			reason, reasonErr := KnowledgeStaleReason(tc.Entry, tc.State)
			if reasonErr != nil || reason != tc.ExpectedReason {
				t.Fatalf("reason %q, error %v, want %q", reason, reasonErr, tc.ExpectedReason)
			}
			_, _, hashErr := KnowledgeStaleHashes(tc.Entry, tc.State, tc.Row)
			if (hashErr == nil) != tc.Accept {
				t.Fatalf("hash error %v, want accept %v", hashErr, tc.Accept)
			}
		})
	}
}

func TestSharedGapProfileBindingVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/profile-binding-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Mode, Change string
		Accept             bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			registry, recipe := "b93756aaff196ca4778064ef244306adba7a9b598b582710cd4f6ad834861856", "33319f4677b884ad4af6f9086581c2d99401f2ac1e5abf60402ff46c303dd6f8"
			if tc.Mode == "enforce" {
				registry, recipe = "b0b75ce397a8afed441ef8d9e6ba6f6d1396731b1bf27820d10203c97ca23058", "0e4627b4a6e81ff2ea8692f4b2a0aa6b4a55bd83b508e0c9d5b64474fbb50d6d"
			}
			specs, profileErr := detector.CheckedGapProfile(tc.Mode, registry, recipe)
			if profileErr != nil {
				t.Fatal(profileErr)
			}
			policy := stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: tc.Mode}}}
			build := GapProfileBinding{Version: 1, ObservationContract: "knowledge-stale-observation/1", GapPolicy: policy, DetectorRegistrySHA256: registry, EvidenceRecipeSHA256: recipe, Detectors: specs, KnowledgeSHA256: "none", KnowledgeReportSHA256: "none"}
			snapshotPolicy, findingsPolicy, runPolicy := policy, policy, policy
			snapshot := stage.Snapshot{GapPolicy: &snapshotPolicy, ExtractRecordContract: stage.ExtractRecordV1, Recipes: map[string]string{"evidence": recipe}}
			findings := FindingsFile{Schema: 3, GapPolicy: &findingsPolicy, Bindings: FindingsBindings{DetectorRegistrySHA256: "sha256:" + registry, EvidenceRecipeSHA256: "sha256:" + recipe}}
			switch tc.Change {
			case "detector":
				build.Detectors[0].Version++
			case "findings_recipe":
				findings.Bindings.EvidenceRecipeSHA256 = "sha256:bad"
			case "findings_policy":
				findingsPolicy.RegistrySHA256 = "bad"
			case "run_policy":
				runPolicy.RegistrySHA256 = "bad"
			case "snapshot_recipe":
				snapshot.Recipes["evidence"] = "bad"
			case "snapshot_extract":
				snapshot.ExtractRecordContract = ""
			}
			err := VerifyGapProfileBinding(build, snapshot, findings, &runPolicy)
			if (err == nil) != tc.Accept {
				t.Fatalf("error %v, accepted %v", err, tc.Accept)
			}
		})
	}
}

func TestSharedGapProfileVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/profile-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Mode, Registry, Recipe string
		Accept                       bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			_, err := detector.CheckedGapProfile(tc.Mode, tc.Registry, tc.Recipe)
			if (err == nil) != tc.Accept {
				t.Fatalf("error %v, accepted %v", err, tc.Accept)
			}
		})
	}
}

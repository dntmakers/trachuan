package releasecheck

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

const fixtureAuthSchemaVersion = 12

func sharedFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "testdata", "release-check", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func encodeJSON(t *testing.T, value any) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(value); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func describeSupported(t *testing.T) SupportedReport {
	t.Helper()
	recipe := embedding.QueryRecipe1()
	running := embedding.Report{ProtocolVersion: 1, RecipeHash: recipe.Hash(), Recipe: recipe}
	client := embedding.NewClient("http://embedder", &http.Client{Transport: recipeTransport{running}})
	report, err := DescribeSupported(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestDescribeSupported_FixtureEqualsGoOutput(t *testing.T) {
	if got := encodeJSON(t, describeSupported(t)); !bytes.Equal(got, sharedFixture(t, "law-supported.json")) {
		t.Fatalf("version-2 describe differs from the shared fixture:\n%s", got)
	}
}

func TestDescribeSupported_DatabaseFixtureEqualsGoOutput(t *testing.T) {
	header, row := fixtureProjection()
	hasher, err := releasechanges.NewHasher(header)
	if err != nil {
		t.Fatal(err)
	}
	if err = hasher.Add(row); err != nil {
		t.Fatal(err)
	}
	report := describeSupported(t)
	report.ChangesProjection = &ProjectionReport{Version: releasechanges.Version, SHA256: hasher.Sum(), Release: header.Release, Previous: header.Predecessor, Counts: hasher.Counts()}
	if got := encodeJSON(t, report); !bytes.Equal(got, sharedFixture(t, "law-supported-database.json")) {
		t.Fatalf("version-2 database smoke differs from the shared fixture:\n%s", got)
	}
}

func TestDescribeSupportedQuery_FixtureEqualsGoOutput(t *testing.T) {
	input := sharedFixture(t, "query-description.json")
	recipe := embedding.QueryRecipe1()
	if want := encodeJSON(t, struct {
		Recipe embedding.Recipe `json:"recipe"`
		SHA256 string           `json:"sha256"`
	}{recipe, recipe.Hash()}); !bytes.Equal(input, want) {
		t.Fatalf("query description fixture differs from the queryembed shape:\n%s", want)
	}
	report, err := DescribeSupportedQuery(t.Context(), bytes.NewReader(input), fixtureAuthSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if got := encodeJSON(t, report); !bytes.Equal(got, sharedFixture(t, "law-supported-stdin.json")) {
		t.Fatalf("version-2 stdin describe differs from the shared fixture:\n%s", got)
	}
}

func TestDescribeSupported_KeysAreClosedPerMode(t *testing.T) {
	keys := func(raw []byte) []string {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		slices.Sort(names)
		return names
	}
	base := []string{"dense_query_hash", "lexical_recipes", "retrieval_recipes", "running_query", "schema_versions", "version"}
	for _, tc := range []struct {
		fixture string
		extra   []string
	}{{"law-supported.json", nil}, {"law-supported-database.json", []string{"changes_projection"}}, {"law-supported-stdin.json", []string{"auth_schema_version"}}} {
		want := slices.Sorted(slices.Values(append(slices.Clone(base), tc.extra...)))
		if got := keys(sharedFixture(t, tc.fixture)); !slices.Equal(got, want) {
			t.Errorf("%s keys %v, want %v", tc.fixture, got, want)
		}
	}
	report := describeSupported(t)
	if report.Version != 2 || !slices.Equal(report.SchemaVersions, corpusdb.SupportedSchemaVersions()) || report.DenseQueryHash != embedding.QueryRecipe1().Hash() || report.AuthSchemaVersion != nil {
		t.Fatalf("unexpected version-2 description: %+v", report)
	}
}

func TestDescribeSupported_ServesEveryAcceptedSharedLexicalCase(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "testdata", "recipes", "lexical.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Recipe string `json:"recipe"`
		Accept bool   `json:"accept"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	report := describeSupported(t)
	if !slices.Equal(report.LexicalRecipes, []lexical.Recipe{lexical.Recipe1(), lexical.Recipe2()}) {
		t.Fatalf("lexical recipes %+v, want recipes 1 and 2 in order", report.LexicalRecipes)
	}
	for _, tc := range cases {
		recipe, decodeErr := lexical.Decode([]byte(tc.Recipe))
		if got := decodeErr == nil && slices.Contains(report.LexicalRecipes, recipe); got != tc.Accept {
			t.Errorf("%s: version 2 serves %t, shared case accepts %t", tc.Name, got, tc.Accept)
		}
	}
}

func TestDescribeSupported_RetrievalPoliciesAreEverySupportedVersionAndStatus(t *testing.T) {
	report := describeSupported(t)
	want := retrieval.SupportedRecipes()
	if len(report.RetrievalRecipes) != len(want) || len(want) != maxRetrievalPolicies {
		t.Fatalf("retrieval policies %d, want %d", len(report.RetrievalRecipes), len(want))
	}
	for i, recipe := range report.RetrievalRecipes {
		if recipe.Hash() != want[i].Hash() || !recipe.Supported() || recipe.Abstention.Threshold != nil || recipe.Abstention.CalibrationSHA256 != "" {
			t.Errorf("policy %d: version %d status %q, want version %d status %q uncalibrated", i, recipe.Version, recipe.Abstention.Status, want[i].Version, want[i].Abstention.Status)
		}
	}
}

func TestDescribeSupported_AdvertisesEveryPolicyTheReaderSupports(t *testing.T) {
	report := describeSupported(t)
	recipe5 := retrieval.Recipe4()
	recipe5.Version, recipe5.Routing = 5, "vn-number/2"
	recipe6 := recipe5
	recipe6.Version = 6
	threshold := 0.5
	for _, base := range []retrieval.Recipe{retrieval.Recipe2(), retrieval.Recipe3(), retrieval.Recipe4(), recipe5, recipe6} {
		for _, status := range []string{retrieval.StatusProvisionalOldProduct, retrieval.StatusOldProductDevelopment} {
			recipe := base
			recipe.Abstention.Status = status
			advertised := slices.ContainsFunc(report.RetrievalRecipes, func(r retrieval.Recipe) bool { return r.Hash() == recipe.Hash() })
			calibrated := recipe
			calibrated.Abstention.Threshold, calibrated.Abstention.CalibrationSHA256 = &threshold, strings.Repeat("a", 64)
			if advertised != calibrated.Supported() {
				t.Errorf("version %d status %q: advertised %t, reader supports %t", recipe.Version, status, advertised, calibrated.Supported())
			}
		}
	}
}

func TestDescribeSupported_ServesEveryAcceptedSharedRetrievalCase(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "testdata", "recipes", "retrieval.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Recipe string `json:"recipe"`
		Accept bool   `json:"accept"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	report := describeSupported(t)
	for _, tc := range cases {
		recipe, decodeErr := retrieval.DecodeRecipe([]byte(tc.Recipe))
		recipe.Abstention.Threshold, recipe.Abstention.CalibrationSHA256 = nil, ""
		served := decodeErr == nil && slices.ContainsFunc(report.RetrievalRecipes, func(r retrieval.Recipe) bool { return r.Hash() == recipe.Hash() })
		if served != tc.Accept {
			t.Errorf("%s: version 2 serves %t, shared case accepts %t", tc.Name, served, tc.Accept)
		}
	}
}

func TestAdvertised_RefusesEmptyDuplicateUnsupportedAndCalibratedEntries(t *testing.T) {
	lexicalRecipes := lexical.SupportedRecipes()
	policies := retrieval.SupportedRecipes()
	if err := advertised(lexicalRecipes, policies); err != nil {
		t.Fatalf("supported sets refused: %v", err)
	}
	unknownLexical := lexical.Recipe2()
	unknownLexical.Version = 3
	unknownPolicy := retrieval.Recipe4()
	unknownPolicy.Version = 6
	unknownStatus := retrieval.Recipe4()
	unknownStatus.Abstention.Status = "other"
	threshold := 0.5
	calibrated := retrieval.Recipe4()
	calibrated.Abstention.Threshold = &threshold
	hashed := retrieval.Recipe4()
	hashed.Abstention.CalibrationSHA256 = strings.Repeat("a", 64)
	nine := append(slices.Clone(policies), policies[:3]...)
	for name, tc := range map[string]struct {
		lexical   []lexical.Recipe
		retrieval []retrieval.Recipe
	}{
		"empty lexical":            {nil, policies},
		"empty retrieval":          {lexicalRecipes, nil},
		"duplicate lexical":        {[]lexical.Recipe{lexical.Recipe1(), lexical.Recipe1()}, policies},
		"duplicate retrieval":      {lexicalRecipes, []retrieval.Recipe{retrieval.Recipe4(), retrieval.Recipe4()}},
		"unsupported lexical":      {[]lexical.Recipe{unknownLexical}, policies},
		"unsupported retrieval":    {lexicalRecipes, []retrieval.Recipe{unknownPolicy}},
		"unknown status":           {lexicalRecipes, []retrieval.Recipe{unknownStatus}},
		"threshold advertised":     {lexicalRecipes, []retrieval.Recipe{calibrated}},
		"calibration hash present": {lexicalRecipes, []retrieval.Recipe{hashed}},
		"nine entries":             {lexicalRecipes, nine},
	} {
		if err := advertised(tc.lexical, tc.retrieval); err == nil {
			t.Errorf("%s: advertised", name)
		}
	}
}

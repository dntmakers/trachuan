package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/apps/server/internal/releasecheck"
	"danny.vn/trachuan/apps/server/migrations"
	"danny.vn/trachuan/internal/embedding"
)

func TestReleaseCheck_RejectsArgumentsBeforeLoadingServeConfig(t *testing.T) {
	for _, args := range [][]string{{"--database"}, {"--database", "auth"}, {"extra"}} {
		var output bytes.Buffer
		err := run(context.Background(), append([]string{"release-check"}, args...), &output, &output)
		if err == nil || !strings.Contains(err.Error(), "release-check arguments") {
			t.Fatalf("args %v: %v", args, err)
		}
	}
}

func TestReleaseCheck_FrameworksAndLawReports(t *testing.T) {
	recipe := embedding.QueryRecipe1()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(embedding.Report{ProtocolVersion: 1, RecipeHash: recipe.Hash(), Recipe: recipe})
	}))
	defer server.Close()
	t.Setenv("SERVER_QUERY_EMBEDDER_URL", server.URL)
	var out bytes.Buffer
	if err := runReleaseCheck(t.Context(), []string{"--kind", "frameworks"}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"schema_versions":[2,3],"retrieval_recipe_versions":[2,4],"lexical_recipe_versions":[1],"query_recipe_hash":"` + recipe.Hash() + `"}` + "\n"
	if out.String() != want {
		t.Fatalf("frameworks report: %s", out.String())
	}
	out.Reset()
	if err := runReleaseCheck(t.Context(), nil, &out); err != nil {
		t.Fatal(err)
	}
	client := embedding.NewClient(server.URL, server.Client())
	law, err := releasecheck.Describe(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	var original bytes.Buffer
	if err = json.NewEncoder(&original).Encode(law); err != nil {
		t.Fatal(err)
	}
	if out.String() != original.String() {
		t.Fatal("law command bytes changed")
	}
}

func TestReleaseCheck_ProjectionArguments(t *testing.T) {
	args := []string{"--database", "corpus_vn_20990102", "--projection-version", "1", "--projection-sha256", strings.Repeat("a", 64), "--projection-release", "20990102", "--projection-previous", "20990101"}
	_, _, projection, err := releaseCheckArguments(args)
	if err != nil || projection == nil || projection.Version != 1 || projection.Release != "20990102" {
		t.Fatalf("projection arguments: %v", err)
	}
	baseline := append([]string(nil), args...)
	baseline[len(baseline)-1] = ""
	if _, _, projection, err = releaseCheckArguments(baseline); err != nil || projection == nil || projection.Previous != "" {
		t.Fatalf("baseline arguments: %v", err)
	}
	for _, bad := range [][]string{args[:4], append([]string{"--kind", "frameworks"}, args...), append(args, "--projection-version", "1")} {
		if _, _, _, err := releaseCheckArguments(bad); err == nil {
			t.Fatal("accepted invalid projection arguments")
		}
	}
}

func TestReleaseCheck_SupportedRecipesArguments(t *testing.T) {
	projection := []string{"--projection-version", "1", "--projection-sha256", strings.Repeat("a", 64), "--projection-release", "20990102", "--projection-previous", "20990101"}
	database := []string{"--database", "corpus_vn_20990102"}
	for _, tc := range []struct {
		args             []string
		supported, stdin bool
	}{
		{nil, false, false},
		{database, false, false},
		{[]string{"--supported-recipes"}, true, false},
		{append([]string{"--supported-recipes"}, database...), true, false},
		{append(slices.Clone(database), "--supported-recipes"), true, false},
		{append(append(slices.Clone(database), "--supported-recipes"), projection...), true, false},
		{[]string{"--supported-recipes", "--query-recipe-stdin"}, true, true},
		{[]string{"--query-recipe-stdin", "--supported-recipes"}, true, true},
	} {
		rest, supported, stdin, err := releaseCheckModes(tc.args)
		if err != nil || supported != tc.supported || stdin != tc.stdin {
			t.Fatalf("args %v: supported %t stdin %t err %v", tc.args, supported, stdin, err)
		}
		if _, _, _, err = releaseCheckArguments(rest); err != nil {
			t.Fatalf("args %v: remaining %v refused: %v", tc.args, rest, err)
		}
	}
	for _, args := range [][]string{
		{"--supported-recipes", "--supported-recipes"},
		{"--supported-recipes", "true"},
		{"--supported-recipes=true"},
		{"--kind", "frameworks", "--supported-recipes"},
		{"--supported-recipes", "--kind", "frameworks", "--database", "frameworks_20990101"},
		{"--query-recipe-stdin"},
		{"--query-recipe-stdin", "--database", "corpus_vn_20990102"},
		{"--supported-recipes", "--query-recipe-stdin", "--query-recipe-stdin"},
		{"--supported-recipes", "--query-recipe-stdin", "--database", "corpus_vn_20990102"},
		append([]string{"--supported-recipes", "--query-recipe-stdin", "--database", "corpus_vn_20990102"}, projection...),
		{"--supported-recipes", "--query-recipe-stdin", "--kind", "frameworks"},
		{"--kind", "frameworks", "--query-recipe-stdin"},
		{"--kind", "frameworks", "--database", "frameworks_20990101", "--query-recipe-stdin"},
		{"--database", "--supported-recipes"},
		{"--projection-previous", "--supported-recipes"},
	} {
		var out bytes.Buffer
		if err := releaseCheck(t.Context(), args, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "release-check arguments") || out.Len() != 0 {
			t.Fatalf("args %v: %v", args, err)
		}
	}
}

func TestReleaseCheck_SupportedRecipesReports(t *testing.T) {
	recipe := embedding.QueryRecipe1()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(embedding.Report{ProtocolVersion: 1, RecipeHash: recipe.Hash(), Recipe: recipe})
	}))
	defer server.Close()
	t.Setenv("SERVER_QUERY_EMBEDDER_URL", server.URL)
	var out bytes.Buffer
	if err := releaseCheck(t.Context(), []string{"--supported-recipes"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "testdata", "release-check", "law-supported.json"))
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(want) || calls.Load() != 1 {
		t.Fatalf("version-2 describe (%d embedder calls):\n%s", calls.Load(), out.String())
	}
	input, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "testdata", "release-check", "query-description.json"))
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err = releaseCheck(t.Context(), []string{"--supported-recipes", "--query-recipe-stdin"}, bytes.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	version, err := migrations.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := releasecheck.DescribeSupportedQuery(t.Context(), bytes.NewReader(input), version)
	if err != nil {
		t.Fatal(err)
	}
	var expected bytes.Buffer
	if err = json.NewEncoder(&expected).Encode(stdin); err != nil {
		t.Fatal(err)
	}
	if out.String() != expected.String() || calls.Load() != 1 {
		t.Fatalf("stdin describe (%d embedder calls):\n%s", calls.Load(), out.String())
	}
	out.Reset()
	if err = releaseCheck(t.Context(), []string{"--supported-recipes", "--query-recipe-stdin"}, strings.NewReader("{}"), &out); err == nil || out.Len() != 0 || calls.Load() != 1 {
		t.Fatalf("invalid stdin description: %v, %d embedder calls, output %q", err, calls.Load(), out.String())
	}
}

func TestReleaseCheck_RejectsKindAndDatabaseMismatch(t *testing.T) {
	for _, args := range [][]string{
		{"--kind", "law"}, {"--kind", "frameworks", "--kind", "frameworks"},
		{"--kind", "frameworks", "--database", "corpus_vn_20990101"},
		{"--database", "frameworks_20990101"}, {"--kind"},
	} {
		var out bytes.Buffer
		if err := runReleaseCheck(t.Context(), args, &out); err == nil || !strings.Contains(err.Error(), "release-check arguments") {
			t.Fatalf("args %v: %v", args, err)
		}
	}
}

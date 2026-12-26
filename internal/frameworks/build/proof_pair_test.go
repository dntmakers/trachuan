//go:build frameworksproof

package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func recordedRunFixture(t *testing.T) (string, map[string][]byte, RunOptions) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	manifests := map[string][]byte{}
	for _, step := range append([]string{"snapshot"}, proofLaterSteps()...) {
		manifests[step], err = os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, err)
	}
	return base, manifests, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
}

func densePair(document, query embedding.Recipe) retrieval.DenseRecipe {
	return retrieval.DenseRecipe{
		Version: 1, Model: document.Model, Dimensions: document.Dimensions,
		Document: document, DocumentHash: document.Hash(), Query: query, QueryHash: query.Hash(),
	}
}

func reportFile(t *testing.T, name string) embedding.Recipe {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "embedding", "recipes", name))
	require.NoError(t, err)
	var report embedding.Recipe
	require.NoError(t, json.Unmarshal(raw, &report))
	return report
}

func otherPairs(t *testing.T) map[string]retrieval.DenseRecipe {
	t.Helper()
	registry, err := embedding.EmbeddedRegistry()
	require.NoError(t, err)
	writer := registry.Writer()
	document, query := reportFile(t, "vi-v2-document-python-3.14.11.json"), reportFile(t, "vi-v2-query-go-1.27.5.json")
	listed := densePair(document, query)
	_, ok := registry.Lookup(embedding.PairHashes{Document: listed.DocumentHash, Query: listed.QueryHash})
	require.True(t, ok)
	documentLanguage, queryLanguage := writer.Document, writer.Query
	documentLanguage.Language, queryLanguage.Language = "invented", "invented"
	relabelled := densePair(writer.Document, writer.Query)
	relabelled.Document.Language = "invented"
	version := densePair(writer.Document, writer.Query)
	version.Version = 2
	return map[string]retrieval.DenseRecipe{
		"another listed pair":     listed,
		"another document report": densePair(document, writer.Query),
		"another query report":    densePair(writer.Document, query),
		"document language":       densePair(documentLanguage, writer.Query),
		"query language":          densePair(writer.Document, queryLanguage),
		"kept hashes":             relabelled,
		"recipe version":          version,
		"no pair":                 {},
	}
}

func TestCheckProofPair_AllowsOnlyTheWriterPair(t *testing.T) {
	registry, err := embedding.EmbeddedRegistry()
	require.NoError(t, err)
	writer := registry.Writer()
	pair, err := ProofWriterPair()
	require.NoError(t, err)
	require.Equal(t, densePair(writer.Document, writer.Query), pair)
	for origin, code := range map[PairOrigin]string{SelectedPair: "freeze", StoredPair: "binding", ServicePair: "runtime"} {
		require.NoError(t, CheckProofPair(pair, origin))
		for name, other := range otherPairs(t) {
			t.Run(name+" "+code, func(t *testing.T) {
				require.Equal(t, code, ProofFailureCode(CheckProofPair(other, origin)))
			})
		}
	}
}

func TestProofDumpPair_ReturnsTheWriterPairInCanonicalForm(t *testing.T) {
	writer, err := json.MarshalIndent(steprecipe.Dense(), "", " ")
	require.NoError(t, err)
	pair, err := ProofDumpPair(writer)
	require.NoError(t, err)
	canonical, err := exactjson.CanonicalJSON(writer)
	require.NoError(t, err)
	require.Equal(t, string(canonical), string(pair))
	decoded, err := DecodeProofPair(writer, StoredPair)
	require.NoError(t, err)
	require.Equal(t, steprecipe.Dense(), decoded)

	_, err = DecodeProofPair([]byte("{}"), ServicePair)
	require.Equal(t, "runtime", ProofFailureCode(err))

	refused := map[string]string{
		"empty": "", "null": "null", "no fields": "{}",
		"extra field":   strings.Replace(string(canonical), "{", `{"invented":true,`, 1),
		"repeated key":  strings.Replace(string(canonical), "{", `{"version":1,`, 1),
		"trailing data": string(canonical) + "{}",
	}
	for name, other := range otherPairs(t) {
		raw, marshalErr := json.Marshal(other)
		require.NoError(t, marshalErr)
		refused[name] = string(raw)
	}
	for name, raw := range refused {
		t.Run(name, func(t *testing.T) {
			got, pairErr := ProofDumpPair(json.RawMessage(raw))
			require.Equal(t, "freeze", ProofFailureCode(pairErr))
			require.Empty(t, got)
		})
	}
}

func TestDecodeProofBuild_RefusesAnotherPair(t *testing.T) {
	others := otherPairs(t)
	base, _, _ := recordedRunFixture(t)
	raw, err := os.ReadFile(filepath.Join(base, "build", "build.json"))
	require.NoError(t, err)
	_, pair, err := decodeProofBuild(raw)
	require.NoError(t, err)
	require.True(t, exactjson.MatchesJSON(pair, steprecipe.Dense()))
	for name, other := range others {
		t.Run(name, func(t *testing.T) {
			changed := buildOnPair(t, raw, other)
			_, _, decodeErr := decodeProofBuild(changed)
			require.Equal(t, "freeze", ProofFailureCode(decodeErr))
			activeErr := ValidateProofActiveRun("20990101", changed, nil, nil, nil, "", 0, pair)
			require.Equal(t, "freeze", ProofFailureCode(activeErr))
		})
	}
}

func TestReadProofRecordedRun_RefusesAnotherPairByItsOwnCode(t *testing.T) {
	base, manifests, options := recordedRunFixture(t)
	for name, tc := range map[string]struct {
		manifest []byte
		want     string
	}{
		"another pair": {bytes.ReplaceAll(manifests["build"], []byte(steprecipe.Dense().Document.Language), []byte("invented")), "freeze"},
		"no pair":      {[]byte(`{"invented":"build"}`), "binding"},
		"not JSON":     {[]byte(`{`), "binding"},
	} {
		t.Run(name, func(t *testing.T) {
			require.NotEqual(t, manifests["build"], tc.manifest)
			changed := maps.Clone(manifests)
			changed["build"] = tc.manifest
			_, err := ReadProofRecordedRun(t.Context(), base, "20990101", options, changed)
			require.Equal(t, tc.want, ProofFailureCode(err))
		})
	}
}

func TestReadProofRecordedRun_ReturnsWhatReplayNeeds(t *testing.T) {
	base, manifests, options := recordedRunFixture(t)
	info, err := ReadProofRecordedRun(t.Context(), base, "20990101", options, manifests)
	require.NoError(t, err, "%v", errors.Unwrap(err))
	buildRaw, err := os.ReadFile(filepath.Join(base, "build", "build.json"))
	require.NoError(t, err)
	var stored struct {
		RetrievalRecipe json.RawMessage `json:"retrieval_recipe"`
	}
	require.NoError(t, json.Unmarshal(buildRaw, &stored))
	require.JSONEq(t, string(stored.RetrievalRecipe), string(info.RetrievalRecipe))
	require.NotEmpty(t, info.Controls)

	signed, err := ReadProofSignedBuild(buildRaw, info.IdentityBytes)
	require.NoError(t, err, "%v", errors.Unwrap(err))
	require.Equal(t, info.RetrievalRecipe, signed.RetrievalRecipe)
	require.Equal(t, info.LexicalRuntime, signed.LexicalRuntime)
}

func TestReadProofSignedBuild_RefusesInvalidRecords(t *testing.T) {
	base, _, _ := recordedRunFixture(t)
	buildRaw, err := os.ReadFile(filepath.Join(base, "build", "build.json"))
	require.NoError(t, err)
	identity, err := os.ReadFile(filepath.Join(base, "build", downstreamIdentityOutput))
	require.NoError(t, err)
	_, err = downstream.ReadIdentity(bytes.NewReader(identity))
	require.NoError(t, err)
	for name, tc := range map[string]struct{ build, identity []byte }{
		"build":           {[]byte(`{}`), identity},
		"lexical runtime": {bytes.ReplaceAll(buildRaw, []byte(`golang.org/x/text`), []byte(`invented`)), identity},
		"identity":        {buildRaw, []byte(`{}`)},
	} {
		t.Run(name, func(t *testing.T) {
			signed, readErr := ReadProofSignedBuild(tc.build, tc.identity)
			require.Equal(t, "binding", ProofFailureCode(readErr))
			require.Empty(t, signed)
		})
	}
}

func TestReadProofSignedBuild_RefusesAnotherPair(t *testing.T) {
	others := otherPairs(t)
	base, _, _ := recordedRunFixture(t)
	raw, err := os.ReadFile(filepath.Join(base, "build", "build.json"))
	require.NoError(t, err)
	identity, err := os.ReadFile(filepath.Join(base, "build", downstreamIdentityOutput))
	require.NoError(t, err)
	for name, other := range others {
		t.Run(name, func(t *testing.T) {
			signed, readErr := ReadProofSignedBuild(buildOnPair(t, raw, other), identity)
			require.Equal(t, "freeze", ProofFailureCode(readErr))
			require.Empty(t, signed)
		})
	}
}

func TestReadProofBuiltRun_RefusesAnotherPair(t *testing.T) {
	others := otherPairs(t)
	base, manifests, options := recordedRunFixture(t)
	for name, other := range others {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(base, "build", "manifest.json"), buildOnPair(t, manifests["build"], other), 0o600))
			run, err := ReadProofBuiltRun(t.Context(), base, "20990101", options)
			require.Equal(t, "binding", ProofFailureCode(err))
			require.Empty(t, run)
		})
	}
}

func buildOnPair(t *testing.T, raw []byte, pair retrieval.DenseRecipe) []byte {
	t.Helper()
	var stored map[string]any
	require.NoError(t, json.Unmarshal(raw, &stored))
	stored["recipe"].(map[string]any)["parameters"].(map[string]any)["dense_recipe"] = pair
	changed, err := json.Marshal(stored)
	require.NoError(t, err)
	return changed
}

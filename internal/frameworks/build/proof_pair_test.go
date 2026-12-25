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
	"testing"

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

func TestProofDumpPair_AllowsOnlyTheCompiledPair(t *testing.T) {
	compiled, err := json.MarshalIndent(steprecipe.Dense(), "", " ")
	require.NoError(t, err)
	pair, err := ProofDumpPair(compiled)
	require.NoError(t, err)
	canonical, err := exactjson.CanonicalJSON(compiled)
	require.NoError(t, err)
	require.Equal(t, string(canonical), string(pair))

	for name, change := range map[string]func(*retrieval.DenseRecipe){
		"document language": func(r *retrieval.DenseRecipe) {
			r.Document.Language = "invented"
			r.DocumentHash = r.Document.Hash()
		},
		"query language": func(r *retrieval.DenseRecipe) {
			r.Query.Language = "invented"
			r.QueryHash = r.Query.Hash()
		},
	} {
		t.Run(name, func(t *testing.T) {
			other := steprecipe.Dense()
			change(&other)
			raw, marshalErr := json.Marshal(other)
			require.NoError(t, marshalErr)
			_, pairErr := ProofDumpPair(raw)
			require.Equal(t, "runtime", ProofFailureCode(pairErr))
		})
	}
	for _, raw := range []string{"", "null", "{}"} {
		_, err = ProofDumpPair(json.RawMessage(raw))
		require.Equal(t, "runtime", ProofFailureCode(err), raw)
	}
}

func TestReadProofRecordedRun_RefusesAnotherPairByItsOwnCode(t *testing.T) {
	base, manifests, options := recordedRunFixture(t)
	for name, tc := range map[string]struct {
		manifest []byte
		want     string
	}{
		"another pair": {bytes.ReplaceAll(manifests["build"], []byte(steprecipe.Dense().Document.Language), []byte("invented")), "runtime"},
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

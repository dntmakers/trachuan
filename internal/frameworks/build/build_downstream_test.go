package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/stretchr/testify/require"
)

func TestDefaultDownstreamProjector_IsProjectLoadedDatabase(t *testing.T) {
	resolved := resolveDownstreamProjector(nil)
	require.NotNil(t, resolved)
	require.Equal(t, reflect.ValueOf(projectLoadedDatabase).Pointer(), reflect.ValueOf(resolved).Pointer())
}

func TestBuildStep_RefusesDatabaseSkippingLoadWithoutTestSeam(t *testing.T) {
	work := fixture(t)
	opts := RunOptions{OCRCapture: &fakeCapture{}}
	err := RunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
	require.ErrorContains(t, err, "build")
	require.ErrorContains(t, err, "downstream identity was not projected")
	require.NoDirExists(t, filepath.Join(work, "20990101", "build"))
}

func TestDecodeBuildManifest_ValidAndRefusals(t *testing.T) {
	hexA := strings.Repeat("a", 64)
	hexB := strings.Repeat("b", 64)
	hexC := strings.Repeat("c", 64)
	hexD := strings.Repeat("d", 64)

	base := func(prev any) map[string]any {
		return map[string]any{
			"dump":             map[string]any{"sha256": hexA, "size": 14},
			"recipe":           buildRecipe(),
			"retrieval_recipe": bootstrapRetrievalRecipe(),
			"case_counts":      []any{},
			"downstream": map[string]any{
				"version":         1,
				"identity_sha256": hexB,
				"changes_sha256":  hexC,
				"previous":        prev,
			},
		}
	}

	t.Run("accepts bootstrap", func(t *testing.T) {
		raw, err := json.Marshal(base(nil))
		require.NoError(t, err)
		got, err := decodeBuildManifest(raw)
		require.NoError(t, err)
		require.NotNil(t, got.Downstream)
		require.Equal(t, downstream.FormatVersion, got.Downstream.Version)
		require.Equal(t, hexB, got.Downstream.IdentitySHA256)
		require.Equal(t, hexC, got.Downstream.ChangesSHA256)
		require.Nil(t, got.Downstream.Previous)
	})

	t.Run("accepts predecessor binding", func(t *testing.T) {
		prev := map[string]any{
			"rel":             "20990101_2",
			"manifest_sha256": hexD,
			"identity_sha256": hexA,
		}
		raw, err := json.Marshal(base(prev))
		require.NoError(t, err)
		got, err := decodeBuildManifest(raw)
		require.NoError(t, err)
		require.NotNil(t, got.Downstream)
		require.Equal(t, &buildDownstreamPrevious{
			Rel:            "20990101_2",
			ManifestSHA256: hexD,
			IdentitySHA256: hexA,
		}, got.Downstream.Previous)
	})

	validPrev := func() map[string]any {
		return map[string]any{
			"rel":             "20990101",
			"manifest_sha256": hexD,
			"identity_sha256": hexA,
		}
	}

	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing downstream", func(m map[string]any) { delete(m, "downstream") }},
		{"null downstream", func(m map[string]any) { m["downstream"] = nil }},
		{"non-object downstream", func(m map[string]any) { m["downstream"] = "bad" }},
		{"missing version", func(m map[string]any) { delete(m["downstream"].(map[string]any), "version") }},
		{"wrong version 2", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = 2 }},
		{"wrong version 0", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = 0 }},
		{"string version", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = "1" }},
		{"float version", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = 1.5 }},
		{"bool version", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = true }},
		{"missing identity_sha256", func(m map[string]any) { delete(m["downstream"].(map[string]any), "identity_sha256") }},
		{"short identity_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["identity_sha256"] = "abcd" }},
		{"uppercase identity_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["identity_sha256"] = strings.Repeat("B", 64) }},
		{"non-string identity_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["identity_sha256"] = 123 }},
		{"missing changes_sha256", func(m map[string]any) { delete(m["downstream"].(map[string]any), "changes_sha256") }},
		{"short changes_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["changes_sha256"] = "abcd" }},
		{"uppercase changes_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["changes_sha256"] = strings.Repeat("C", 64) }},
		{"non-hex changes_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["changes_sha256"] = strings.Repeat("g", 64) }},
		{"missing previous key", func(m map[string]any) { delete(m["downstream"].(map[string]any), "previous") }},
		{"extra key in downstream", func(m map[string]any) { m["downstream"].(map[string]any)["extra"] = 1 }},
		{"extra top-level key", func(m map[string]any) { m["extra"] = 1 }},
		{"previous string", func(m map[string]any) { m["downstream"].(map[string]any)["previous"] = "20990101" }},
		{"previous array", func(m map[string]any) { m["downstream"].(map[string]any)["previous"] = []any{} }},
		{"previous missing rel", func(m map[string]any) {
			p := validPrev()
			delete(p, "rel")
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous missing manifest_sha256", func(m map[string]any) {
			p := validPrev()
			delete(p, "manifest_sha256")
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous missing identity_sha256", func(m map[string]any) {
			p := validPrev()
			delete(p, "identity_sha256")
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous extra key", func(m map[string]any) {
			p := validPrev()
			p["extra"] = 1
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous invalid rel date", func(m map[string]any) {
			p := validPrev()
			p["rel"] = "20990230"
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous invalid rel suffix zero", func(m map[string]any) {
			p := validPrev()
			p["rel"] = "20990101_0"
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous non-string rel", func(m map[string]any) {
			p := validPrev()
			p["rel"] = 20990101
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous uppercase manifest_sha256", func(m map[string]any) {
			p := validPrev()
			p["manifest_sha256"] = strings.Repeat("D", 64)
			m["downstream"].(map[string]any)["previous"] = p
		}},
		{"previous malformed identity_sha256", func(m map[string]any) {
			p := validPrev()
			p["identity_sha256"] = "bad"
			m["downstream"].(map[string]any)["previous"] = p
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := base(nil)
			tc.mutate(m)
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			_, err = decodeBuildManifest(raw)
			require.Error(t, err)
		})
	}

	t.Run("raw float 1.0 version refused", func(t *testing.T) {
		raw, err := json.Marshal(base(nil))
		require.NoError(t, err)
		raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1.0`), 1)
		_, err = decodeBuildManifest(raw)
		require.Error(t, err)
	})

	t.Run("duplicate key refused", func(t *testing.T) {
		raw, err := json.Marshal(base(nil))
		require.NoError(t, err)
		raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1)
		_, err = decodeBuildManifest(raw)
		require.Error(t, err)
	})
}

func TestBuild_ResumeAndAlteredDownstreamFiles(t *testing.T) {
	work := fixture(t)
	var out bytes.Buffer
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	base := filepath.Join(work, "20990101")
	dir := filepath.Join(base, "build")
	require.FileExists(t, filepath.Join(dir, "identity.jsonl"))
	require.FileExists(t, filepath.Join(dir, "changes.jsonl"))

	out.Reset()
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	require.Contains(t, out.String(), "build skipped")

	t.Run("altered identity.jsonl invalidates resume", func(t *testing.T) {
		orig, err := os.ReadFile(filepath.Join(dir, "identity.jsonl"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "identity.jsonl"), orig, 0600) })
		require.NoError(t, os.WriteFile(filepath.Join(dir, "identity.jsonl"), append(bytes.Clone(orig), 'x'), 0600))
		require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build: output validation failed")
	})

	t.Run("hash-consistent altered identity.jsonl fails build manifest check", func(t *testing.T) {
		origID, err := os.ReadFile(filepath.Join(dir, "identity.jsonl"))
		require.NoError(t, err)
		origManifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		require.NoError(t, err)
		t.Cleanup(func() {
			_ = os.WriteFile(filepath.Join(dir, "identity.jsonl"), origID, 0600)
			_ = os.WriteFile(filepath.Join(dir, "manifest.json"), origManifest, 0600)
		})
		mutated := append(bytes.Clone(origID), '\n')
		require.NoError(t, os.WriteFile(filepath.Join(dir, "identity.jsonl"), mutated, 0600))
		m := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
		m.Outputs["identity.jsonl"] = digest(mutated)
		mData, err := json.Marshal(m)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), append(mData, '\n'), 0600))
		require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build manifest mismatch")
	})

	t.Run("evaluate refuses build.json without downstream", func(t *testing.T) {
		origBuild, err := os.ReadFile(filepath.Join(dir, "build.json"))
		require.NoError(t, err)
		origManifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		require.NoError(t, err)
		t.Cleanup(func() {
			_ = os.WriteFile(filepath.Join(dir, "build.json"), origBuild, 0600)
			_ = os.WriteFile(filepath.Join(dir, "manifest.json"), origManifest, 0600)
		})
		var rawMap map[string]any
		require.NoError(t, json.Unmarshal(origBuild, &rawMap))
		delete(rawMap, "downstream")
		without, err := json.Marshal(rawMap)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "build.json"), append(without, '\n'), 0600))
		m := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
		m.Outputs["build.json"] = digest(append(without, '\n'))
		mData, err := json.Marshal(m)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), append(mData, '\n'), 0600))
		err = evaluateStep(context.Background(), base, t.TempDir(), DatabaseRequest{Rel: "20990101"}, fakeDatabase{})
		require.Error(t, err)
	})
}

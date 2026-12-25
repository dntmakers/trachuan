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

	"danny.vn/trachuan/internal/frameworks/parse"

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
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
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

	t.Run("closed build and retrieval versions", func(t *testing.T) {
		for _, field := range []string{"build", "draft", "measured"} {
			for _, tc := range []struct {
				name  string
				value any
				valid bool
			}{
				{"integer", 2, true}, {"decimal", json.Number("2.0"), false},
				{"precise decimal", json.Number("2.00000000000000001"), false},
				{"string", "2", false}, {"null", json.RawMessage("null"), false},
				{"missing", nil, false}, {"unsupported", 3, false},
			} {
				t.Run(field+"/"+tc.name, func(t *testing.T) {
					value := base(nil)
					r := buildRecipe()
					draft := r.Parameters["retrieval_recipe"].(map[string]any)
					measured := value["retrieval_recipe"].(map[string]any)
					switch field {
					case "build":
						raw, err := json.Marshal(r)
						require.NoError(t, err)
						var object map[string]any
						require.NoError(t, json.Unmarshal(raw, &object))
						if tc.value == nil {
							delete(object, "version")
						} else {
							object["version"] = tc.value
						}
						value["recipe"] = object
					case "draft", "measured":
						target := draft
						if field == "measured" {
							target = measured
						}
						if tc.value == nil {
							delete(target, "version")
						} else {
							target["version"] = tc.value
						}
						value["recipe"] = r
					}
					raw, err := json.Marshal(value)
					require.NoError(t, err)
					_, err = decodeBuildManifest(raw)
					if tc.valid {
						require.NoError(t, err)
					} else {
						require.Error(t, err)
					}
				})
			}
		}
	})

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
		name    string
		mutate  func(map[string]any)
		wantErr string
	}{
		{"missing downstream", func(m map[string]any) { delete(m, "downstream") }, "build manifest downstream missing"},
		{"null downstream", func(m map[string]any) { m["downstream"] = nil }, "build downstream must be JSON object"},
		{"non-object downstream", func(m map[string]any) { m["downstream"] = "bad" }, "build downstream must be JSON object"},
		{"missing version", func(m map[string]any) { delete(m["downstream"].(map[string]any), "version") }, "invalid build downstream version"},
		{"wrong version 2", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = 2 }, "invalid build downstream version"},
		{"wrong version 0", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = 0 }, "invalid build downstream version"},
		{"string version", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = "1" }, "invalid build downstream version"},
		{"float version", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = 1.5 }, "invalid build downstream version"},
		{"bool version", func(m map[string]any) { m["downstream"].(map[string]any)["version"] = true }, "invalid build downstream version"},
		{"missing identity_sha256", func(m map[string]any) { delete(m["downstream"].(map[string]any), "identity_sha256") }, "invalid build downstream identity digest"},
		{"short identity_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["identity_sha256"] = "abcd" }, "invalid build downstream identity digest"},
		{"uppercase identity_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["identity_sha256"] = strings.Repeat("B", 64) }, "invalid build downstream identity digest"},
		{"non-string identity_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["identity_sha256"] = 123 }, "invalid build downstream identity digest"},
		{"missing changes_sha256", func(m map[string]any) { delete(m["downstream"].(map[string]any), "changes_sha256") }, "invalid build downstream changes digest"},
		{"short changes_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["changes_sha256"] = "abcd" }, "invalid build downstream changes digest"},
		{"uppercase changes_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["changes_sha256"] = strings.Repeat("C", 64) }, "invalid build downstream changes digest"},
		{"non-hex changes_sha256", func(m map[string]any) { m["downstream"].(map[string]any)["changes_sha256"] = strings.Repeat("g", 64) }, "invalid build downstream changes digest"},
		{"missing previous key", func(m map[string]any) { delete(m["downstream"].(map[string]any), "previous") }, "build downstream previous missing"},
		{"extra key in downstream", func(m map[string]any) { m["downstream"].(map[string]any)["extra"] = 1 }, "unknown build downstream key"},
		{"case-folded key in downstream", func(m map[string]any) {
			d := m["downstream"].(map[string]any)
			d["Version"] = d["version"]
			delete(d, "version")
		}, "unknown build downstream key"},
		{"extra top-level key", func(m map[string]any) { m["extra"] = 1 }, "unknown build manifest key"},
		{"case-folded top-level key Dump", func(m map[string]any) {
			m["Dump"] = m["dump"]
			delete(m, "dump")
		}, "unknown build manifest key"},
		{"unknown nested key in dump", func(m map[string]any) {
			m["dump"].(map[string]any)["extra"] = 1
		}, "decode build manifest"},
		{"previous string", func(m map[string]any) { m["downstream"].(map[string]any)["previous"] = "20990101" }, "build downstream previous must be JSON object"},
		{"previous array", func(m map[string]any) { m["downstream"].(map[string]any)["previous"] = []any{} }, "build downstream previous must be JSON object"},
		{"previous missing rel", func(m map[string]any) {
			p := validPrev()
			delete(p, "rel")
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous release"},
		{"previous missing manifest_sha256", func(m map[string]any) {
			p := validPrev()
			delete(p, "manifest_sha256")
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous manifest digest"},
		{"previous missing identity_sha256", func(m map[string]any) {
			p := validPrev()
			delete(p, "identity_sha256")
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous identity digest"},
		{"previous extra key", func(m map[string]any) {
			p := validPrev()
			p["extra"] = 1
			m["downstream"].(map[string]any)["previous"] = p
		}, "unknown build downstream previous key"},
		{"previous case-folded key Rel", func(m map[string]any) {
			p := validPrev()
			p["Rel"] = p["rel"]
			delete(p, "rel")
			m["downstream"].(map[string]any)["previous"] = p
		}, "unknown build downstream previous key"},
		{"previous invalid rel date", func(m map[string]any) {
			p := validPrev()
			p["rel"] = "20990230"
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous release"},
		{"previous invalid rel suffix zero", func(m map[string]any) {
			p := validPrev()
			p["rel"] = "20990101_0"
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous release"},
		{"previous non-string rel", func(m map[string]any) {
			p := validPrev()
			p["rel"] = 20990101
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous release"},
		{"previous uppercase manifest_sha256", func(m map[string]any) {
			p := validPrev()
			p["manifest_sha256"] = strings.Repeat("D", 64)
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous manifest digest"},
		{"previous malformed identity_sha256", func(m map[string]any) {
			p := validPrev()
			p["identity_sha256"] = "bad"
			m["downstream"].(map[string]any)["previous"] = p
		}, "invalid build downstream previous identity digest"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := base(nil)
			tc.mutate(m)
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			_, err = decodeBuildManifest(raw)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}

	t.Run("non-object root refused", func(t *testing.T) {
		_, err := decodeBuildManifest([]byte("[]"))
		require.ErrorContains(t, err, "build manifest must be JSON object")
	})

	t.Run("raw float 1.0 version refused", func(t *testing.T) {
		raw, err := json.Marshal(base(nil))
		require.NoError(t, err)
		raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1.0`), 1)
		_, err = decodeBuildManifest(raw)
		require.ErrorContains(t, err, "invalid build downstream version")
	})

	t.Run("duplicate key refused", func(t *testing.T) {
		raw, err := json.Marshal(base(nil))
		require.NoError(t, err)
		raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1)
		_, err = decodeBuildManifest(raw)
		require.ErrorContains(t, err, "decode build manifest")
	})

	t.Run("trailing tokens after root object refused", func(t *testing.T) {
		raw, err := json.Marshal(base(nil))
		require.NoError(t, err)
		for _, suffix := range []string{" {}", " 1", "\ntrue"} {
			_, err = decodeBuildManifest(append(bytes.Clone(raw), []byte(suffix)...))
			require.ErrorContains(t, err, "decode build manifest")
		}
	})
}

func makeFrozenPredecessorFixture(t *testing.T, version int, identityBytes, manifestBytes []byte) *snapshotParseInputs {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "trachuan"), 0700))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "previous"), 0700))
	reportBytes := []byte(`{"version":1,"rel":"20990101","quality_pass":true,"cases":[]}`)
	sigstoreBytes := []byte(`{"bundle":"invented"}`)
	outputs := map[string]string{}
	inputs := map[string]*string{}

	writeFrozen := func(name string, data []byte) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), data, 0600))
		h := digest(data)
		outputs[name] = h
		inputs[name] = &h
	}
	if identityBytes != nil && manifestBytes != nil {
		writeFrozen(previousReportInput, reportBytes)
		writeFrozen(previousIdentityInput, identityBytes)
		writeFrozen(previousManifestInput, manifestBytes)
		writeFrozen(previousSigstoreInput, sigstoreBytes)
	} else {
		for _, key := range predecessorInputs() {
			inputs[key] = nil
		}
	}
	return &snapshotParseInputs{
		dir:      dir,
		outputs:  outputs,
		manifest: manifest{Recipe: recipe{Name: "snapshot", Version: version}, Inputs: inputs, Outputs: outputs},
		files:    map[string][]byte{},
		hashes:   map[string]string{},
		loaded:   map[string]bool{},
	}
}

func TestReadFrozenPredecessor(t *testing.T) {
	validIdentity := []byte("{\"kind\":\"header\",\"law_basis\":{},\"rel\":\"20990101\",\"version\":1}\n")
	validManifest := []byte(`{"rel":"20990101","verified":"manifest"}`)

	t.Run("accepts bootstrap snapshot 4", func(t *testing.T) {
		frozen := makeFrozenPredecessorFixture(t, 4, nil, nil)
		id, binding, err := readFrozenPredecessor(frozen)
		require.NoError(t, err)
		require.Nil(t, id)
		require.Nil(t, binding)
	})

	for _, tc := range []struct {
		name    string
		version int
	}{
		{"accepts bootstrap legacy snapshot v2", 2},
		{"accepts bootstrap legacy snapshot v3", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frozen := &snapshotParseInputs{
				dir:      t.TempDir(),
				outputs:  map[string]string{},
				manifest: manifest{Recipe: recipe{Name: "snapshot", Version: tc.version}, Inputs: map[string]*string{previousReportInput: nil}},
				files:    map[string][]byte{},
				hashes:   map[string]string{},
				loaded:   map[string]bool{},
			}
			id, binding, err := readFrozenPredecessor(frozen)
			require.NoError(t, err)
			require.Nil(t, id)
			require.Nil(t, binding)
		})
	}

	t.Run("accepts predecessor snapshot 4", func(t *testing.T) {
		frozen := makeFrozenPredecessorFixture(t, 4, validIdentity, validManifest)
		id, binding, err := readFrozenPredecessor(frozen)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.Equal(t, "20990101", id.Header.Rel)
		require.Equal(t, &buildDownstreamPrevious{
			Rel:            "20990101",
			ManifestSHA256: digest(validManifest),
			IdentitySHA256: digest(validIdentity),
		}, binding)
	})

	for _, key := range predecessorInputs() {
		t.Run("partial predecessor key null "+key, func(t *testing.T) {
			frozen := makeFrozenPredecessorFixture(t, 4, validIdentity, validManifest)
			frozen.manifest.Inputs[key] = nil
			_, _, err := readFrozenPredecessor(frozen)
			require.ErrorContains(t, err, "incomplete frozen predecessor inputs")
		})
		t.Run("partial predecessor key absent "+key, func(t *testing.T) {
			frozen := makeFrozenPredecessorFixture(t, 4, nil, nil)
			delete(frozen.manifest.Inputs, key)
			_, _, err := readFrozenPredecessor(frozen)
			require.ErrorContains(t, err, "incomplete frozen predecessor inputs")
		})
	}

	for _, tc := range []struct {
		name    string
		version int
	}{
		{"legacy snapshot v2 with bound previous report refused", 2},
		{"legacy snapshot v3 with bound previous report refused", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := strings.Repeat("a", 64)
			frozen := &snapshotParseInputs{
				dir:      t.TempDir(),
				outputs:  map[string]string{previousReportInput: h},
				manifest: manifest{Recipe: recipe{Name: "snapshot", Version: tc.version}, Inputs: map[string]*string{previousReportInput: &h}},
				files:    map[string][]byte{},
				hashes:   map[string]string{},
				loaded:   map[string]bool{},
			}
			_, _, err := readFrozenPredecessor(frozen)
			require.ErrorContains(t, err, "legacy snapshot predecessor lacks frozen identity")
		})
	}

	t.Run("malformed frozen identity refused without leaking text", func(t *testing.T) {
		secret := "PRIVATE_FROZEN_IDENTITY_MARKER_99"
		frozen := makeFrozenPredecessorFixture(t, 4, []byte("{not-json "+secret+"}\n"), validManifest)
		_, _, err := readFrozenPredecessor(frozen)
		require.ErrorContains(t, err, "read frozen previous identity")
		require.NotContains(t, err.Error(), secret)
	})

	t.Run("invalid rel in frozen identity header refused", func(t *testing.T) {
		badRel := []byte("{\"kind\":\"header\",\"law_basis\":{},\"rel\":\"20990230\",\"version\":1}\n")
		frozen := makeFrozenPredecessorFixture(t, 4, badRel, validManifest)
		_, _, err := readFrozenPredecessor(frozen)
		require.ErrorContains(t, err, "read frozen previous identity")
		require.NotContains(t, err.Error(), "20990230")
	})

	t.Run("bound predecessor refuses nil cached read", func(t *testing.T) {
		frozen := makeFrozenPredecessorFixture(t, 4, validIdentity, validManifest)
		frozen.loaded[previousIdentityInput] = true
		frozen.files[previousIdentityInput] = nil
		_, _, err := readFrozenPredecessor(frozen)
		require.ErrorContains(t, err, "frozen predecessor input missing")
	})
	t.Run("bound predecessor refuses nil cached manifest read", func(t *testing.T) {
		frozen := makeFrozenPredecessorFixture(t, 4, validIdentity, validManifest)
		frozen.loaded[previousManifestInput] = true
		frozen.files[previousManifestInput] = nil
		_, _, err := readFrozenPredecessor(frozen)
		require.ErrorContains(t, err, "frozen predecessor input missing")
	})
	for _, name := range []string{previousIdentityInput, previousManifestInput} {
		t.Run("bound predecessor refuses changed "+name, func(t *testing.T) {
			frozen := makeFrozenPredecessorFixture(t, 4, validIdentity, validManifest)
			require.NoError(t, os.WriteFile(filepath.Join(frozen.dir, name), []byte(`{"changed":true}`), 0600))
			_, _, err := readFrozenPredecessor(frozen)
			require.ErrorContains(t, err, "snapshot input changed")
		})
	}
}

func TestWriteBuildDownstream_BindingMismatch(t *testing.T) {
	prev := downstream.Identity{
		Header: downstream.IdentityHeader{Version: downstream.FormatVersion, Rel: "20990101", LawBasis: map[string]string{}},
	}
	curr := downstream.Identity{
		Header: downstream.IdentityHeader{Version: downstream.FormatVersion, Rel: "20990102", LawBasis: map[string]string{}},
	}
	var prevBuf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&prevBuf, prev))
	prevSHA := digest(prevBuf.Bytes())
	manifestSHA := strings.Repeat("d", 64)

	validBinding := func() *buildDownstreamPrevious {
		return &buildDownstreamPrevious{
			Rel:            "20990101",
			ManifestSHA256: manifestSHA,
			IdentitySHA256: prevSHA,
		}
	}

	t.Run("accepts matching predecessor binding", func(t *testing.T) {
		dir := t.TempDir()
		down, err := writeBuildDownstream(dir, newStagedOutputs(dir), &prev, validBinding(), curr)
		require.NoError(t, err)
		require.Equal(t, validBinding(), down.Previous)
	})

	t.Run("refuses previous identity with nil binding", func(t *testing.T) {
		dir := t.TempDir()
		_, err := writeBuildDownstream(dir, newStagedOutputs(dir), &prev, nil, curr)
		require.ErrorContains(t, err, "downstream bootstrap binding mismatch")
	})

	t.Run("refuses nil previous identity with non-nil binding", func(t *testing.T) {
		dir := t.TempDir()
		_, err := writeBuildDownstream(dir, newStagedOutputs(dir), nil, validBinding(), curr)
		require.ErrorContains(t, err, "downstream previous binding missing from changes")
	})

	t.Run("refuses rel mismatch", func(t *testing.T) {
		dir := t.TempDir()
		b := validBinding()
		b.Rel = "20990103"
		_, err := writeBuildDownstream(dir, newStagedOutputs(dir), &prev, b, curr)
		require.ErrorContains(t, err, "downstream previous release mismatch")
	})

	t.Run("refuses invalid manifest_sha256", func(t *testing.T) {
		dir := t.TempDir()
		b := validBinding()
		b.ManifestSHA256 = "not-a-digest"
		_, err := writeBuildDownstream(dir, newStagedOutputs(dir), &prev, b, curr)
		require.ErrorContains(t, err, "invalid downstream previous manifest digest")
	})

	t.Run("refuses identity_sha256 mismatch", func(t *testing.T) {
		dir := t.TempDir()
		b := validBinding()
		b.IdentitySHA256 = strings.Repeat("e", 64)
		_, err := writeBuildDownstream(dir, newStagedOutputs(dir), &prev, b, curr)
		require.ErrorContains(t, err, "downstream previous identity digest mismatch")
	})
}

func TestBuild_NonBootstrapRunStepReadsBothPredecessorFiles(t *testing.T) {
	fixture(t)
	source, checkedWork, err := prepare()
	require.NoError(t, err)
	pred := stagePredecessor(t, source, checkedWork, "20990101")
	verifiedManifest := []byte(`{"rel":"20990101","verified":"manifest-runstep"}`)
	verifiedBundle := []byte(`{"verified":"bundle-runstep"}`)
	calls := 0
	m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
	opts := RunOptions{
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, verifiedManifest, verifiedBundle, &calls),
		projectDownstream: syntheticDownstreamProjector,
		inspectRestored:   syntheticRestoredInspector,
	}

	ctx := context.Background()
	base := filepath.Join(checkedWork, "20990102")
	require.NoError(t, os.MkdirAll(base, 0700))
	request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build"} {
		require.NoError(t, testRunStep(ctx, base, step, request, source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts), step)
	}
	require.Equal(t, 1, calls)

	dir := filepath.Join(base, "build")
	rawBuild, err := os.ReadFile(filepath.Join(dir, "build.json"))
	require.NoError(t, err)
	bm, err := decodeBuildManifest(rawBuild)
	require.NoError(t, err)
	require.Equal(t, &buildDownstreamPrevious{
		Rel:            "20990101",
		ManifestSHA256: digest(verifiedManifest),
		IdentitySHA256: digest(pred.identity),
	}, bm.Downstream.Previous)

	chBytes, err := os.ReadFile(filepath.Join(dir, "changes.jsonl"))
	require.NoError(t, err)
	ch, err := downstream.ReadChanges(bytes.NewReader(chBytes))
	require.NoError(t, err)
	require.False(t, ch.Header.Baseline)
	require.Equal(t, &downstream.PreviousRelease{
		Rel:            "20990101",
		IdentitySHA256: digest(pred.identity),
	}, ch.Header.Previous)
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

	for _, name := range []string{"identity.jsonl", "changes.jsonl"} {
		t.Run("missing "+name+" invalidates resume", func(t *testing.T) {
			path := filepath.Join(dir, name)
			orig, err := os.ReadFile(path)
			require.NoError(t, err)
			t.Cleanup(func() { _ = os.WriteFile(path, orig, 0600) })
			require.NoError(t, os.Remove(path))
			require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build: output validation failed")
		})

		t.Run("altered "+name+" on disk invalidates resume", func(t *testing.T) {
			path := filepath.Join(dir, name)
			orig, err := os.ReadFile(path)
			require.NoError(t, err)
			t.Cleanup(func() { _ = os.WriteFile(path, orig, 0600) })
			require.NoError(t, os.WriteFile(path, append(bytes.Clone(orig), 'x'), 0600))
			require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build: output validation failed")
		})

		t.Run("hash-consistent altered "+name+" fails build manifest check", func(t *testing.T) {
			path := filepath.Join(dir, name)
			origFile, err := os.ReadFile(path)
			require.NoError(t, err)
			origManifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
			require.NoError(t, err)
			t.Cleanup(func() {
				_ = os.WriteFile(path, origFile, 0600)
				_ = os.WriteFile(filepath.Join(dir, "manifest.json"), origManifest, 0600)
			})
			mutated := append(bytes.Clone(origFile), '\n')
			require.NoError(t, os.WriteFile(path, mutated, 0600))
			m := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
			m.Outputs[name] = digest(mutated)
			mData, err := json.Marshal(m)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), append(mData, '\n'), 0600))
			require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build: build manifest mismatch")
		})
	}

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
		err = evaluateStep(context.Background(), base, t.TempDir(), DatabaseRequest{Rel: "20990101"}, fakeDatabase{}, testStepSnapshot(t, base, parse.Default()))
		require.ErrorContains(t, err, "build manifest downstream missing")
	})
}

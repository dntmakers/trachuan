package evidence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
)

func installSyntheticSignedCapsule(t *testing.T, f *fixture, hasEvidence bool) (releasechange.VerifiedPredecessor, []byte) {
	t.Helper()
	root, err := filepath.EvalSymlinks(f.env.Artifacts.Root)
	if err != nil {
		t.Fatal(err)
	}
	f.env.Artifacts.Root = root
	recipe := retrieval.Recipe3()
	recipeBytes, err := recipe.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var recipeObject any
	decoder := json.NewDecoder(bytes.NewReader(recipeBytes))
	decoder.UseNumber()
	if err = decoder.Decode(&recipeObject); err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal(map[string]any{"version": 4, "scorer": "agent-eval/6", "status": "complete", "country": "vn", "rel": previousRel,
		"retrieval_recipe": recipeObject, "recipes": map[string]string{"retrieval": recipe.Hash()}})
	if err != nil {
		t.Fatal(err)
	}
	reportHash, dumpHash, buildHash := bareSHA256(report), strings.Repeat("a", 64), strings.Repeat("b", 64)
	manifest := map[string]any{"kind": "trachuan.corpus-release", "version": 1, "country": "vn", "rel": previousRel,
		"database": "corpus_vn_" + previousRel, "previous": "20981231_1", "dump": map[string]any{"sha256": dumpHash, "object": "vn/" + previousRel + "/corpus.dump", "size": 1},
		"repository": "dntmakers/trachuan", "commit": strings.Repeat("1", 40), "sequence": 1, "schema_version": 8,
		"extensions": map[string]any{"vector": "1.0", "ltree": "1.0"}, "heading_evidence": map[string]any{"projection": 1, "scan_sha256": strings.Repeat("a", 64), "exclusions_sha256": strings.Repeat("a", 64)},
		"report": map[string]any{"sha256": reportHash, "quality_pass": true}, "build_artifact_sha256": buildHash,
		"recipes": map[string]any{"retrieval": recipeObject, "dense": map[string]any{"query_hash": strings.Repeat("2", 64)}, "lexical": map[string]any{"version": 1}, "chunk": map[string]any{"version": 1}}}
	members := map[string][]byte{stage.PreviousReportFile: report, releasechange.PredecessorBundleFile: []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)}
	var findings, identity []byte
	var validated *releasechange.ValidatedIdentity
	if hasEvidence {
		fixtureBytes, readErr := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/historical-raw-vectors.json")
		if readErr != nil {
			t.Fatal(readErr)
		}
		var fixture struct{ Cases []struct{ Payload string } }
		if decodeErr := json.Unmarshal(fixtureBytes, &fixture); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		var obj map[string]any
		if decodeErr := json.Unmarshal([]byte(fixture.Cases[0].Payload), &obj); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		bindings := obj["bindings"].(map[string]any)
		bindings["rel"], bindings["report_sha256"], bindings["dump_sha256"], bindings["build_artifact_sha256"] = previousRel, "sha256:"+reportHash, "sha256:"+dumpHash, "sha256:"+buildHash
		findings, err = json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		header, encodeErr := json.Marshal(releasechange.IdentityHeader{Schema: 1, Bindings: releasechange.IdentityBindings{Rel: previousRel, DumpSHA256: "sha256:" + dumpHash, BuildArtifactSHA256: "sha256:" + buildHash, ReportSHA256: "sha256:" + reportHash}})
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		identity = append(append(header, '\n'), []byte(`{"type":"document","key":"vn:vbpl:2099001","number_norm":"1/2099/TT","status_class":"in_force","eff_from":"2099-01-01","eff_to":null,"is_current":true,"validity_conflict":false,"text_source":"source_tree","text_complete":true}`+"\n")...)
		checked, validateErr := releasechange.ValidateIdentityStream(bytes.NewReader(identity))
		if validateErr != nil {
			t.Fatal(validateErr)
		}
		validated = &checked
		manifest["evidence"] = map[string]any{"findings_sha256": bareSHA256(findings), "identity_sha256": bareSHA256(identity), "changes_sha256": strings.Repeat("c", 64)}
		members[releasechange.PredecessorFindingsFile], members[releasechange.PredecessorIdentityFile] = findings, identity
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	result := &releaseverify.Result{Manifest: releaseverify.Manifest(manifest), ManifestBytes: manifestBytes, BundleBytes: members[releasechange.PredecessorBundleFile], SHA256: bareSHA256(manifestBytes)}
	verified, err := releasechange.VerifySignedPredecessor(result, "vn", testRel, report, findings, validated)
	if err != nil {
		t.Fatalf("synthetic verified predecessor: %v", err)
	}
	members[releasechange.PredecessorManifestFile] = manifestBytes
	published, err := f.env.Artifacts.PublishContent(context.Background(), "previous-report", releasechange.PredecessorCapsuleRecipeHash(), func(dir string) error {
		for name, value := range members {
			if writeErr := os.WriteFile(filepath.Join(dir, name), value, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if published.SHA256 != verified.ArtifactSHA256 {
		t.Fatal("synthetic capsule hash differs")
	}
	proof, lock := verified.Proof(), verified.LockedPredecessor()
	f.run.Snapshot.PredecessorProof, f.run.Snapshot.LockedPredecessor = &proof, &lock
	f.run.Snapshot.PreviousReport = &stage.PreviousReport{SHA256: reportHash, Path: published.Path}
	f.report["previous_diff"] = map[string]any{"previous": map[string]string{"country": "vn", "rel": previousRel, "report_sha256": reportHash}}
	refreshAuthorityEval(t, f, "[]")
	loaded, err := releasechange.LoadVerifiedPredecessor(context.Background(), f.env.Artifacts, f.run)
	if err != nil {
		t.Fatal(err)
	}
	return loaded, identity
}

func TestSchema3PredecessorStreamUsesPinnedDescriptor(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, identity := installSyntheticSignedCapsule(t, f, true)
	called := false
	err := withSchema3PredecessorIdentity(context.Background(), f.env, f.run, &previous, func(reader io.ReaderAt, size int64) error {
		called = true
		file, ok := reader.(*os.File)
		if !ok {
			return fmt.Errorf("expected staged descriptor")
		}
		if _, statErr := os.Stat(file.Name()); !os.IsNotExist(statErr) {
			return fmt.Errorf("staged file remains reachable")
		}
		got, readErr := io.ReadAll(io.NewSectionReader(reader, 0, size))
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(got, identity) {
			return fmt.Errorf("staged identity differs")
		}
		return nil
	})
	if err != nil || !called {
		t.Fatalf("pinned predecessor stream: called=%v err=%v", called, err)
	}
}

func TestSchema3PredecessorStreamRejectsCorruptCapsule(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, identity := installSyntheticSignedCapsule(t, f, true)
	path := filepath.Join(f.env.Artifacts.Abs(f.run.Snapshot.PreviousReport.Path), releasechange.PredecessorIdentityFile)
	tampered := bytes.Replace(identity, []byte("1/2099/TT"), []byte("2/2099/TT"), 1)
	if bytes.Equal(tampered, identity) {
		t.Fatal("synthetic mutation missing")
	}
	if err := os.WriteFile(path, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	called := false
	err := withPinnedSchema3Identity(context.Background(), f.env, f.run, previous, func(io.ReaderAt, int64) error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("corrupt predecessor consumed: called=%v err=%v", called, err)
	}
}

func TestSchema3PredecessorStreamNoPreviousCannotPublish(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, err := releasechange.LoadVerifiedPredecessor(context.Background(), f.env.Artifacts, f.run)
	if err != nil {
		t.Fatal(err)
	}
	if err = checkSchema3FindingPredecessor(&previous, "none"); err != nil {
		t.Fatal(err)
	}
	called := false
	err = withSchema3PredecessorIdentity(context.Background(), f.env, f.run, &previous, func(io.ReaderAt, int64) error { called = true; return nil })
	if err == nil || called {
		t.Fatal("no-previous predecessor reached sidecar publication")
	}
}

func TestSchema3PredecessorStreamMissingPromisedMember(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, true)
	path := filepath.Join(f.env.Artifacts.Abs(f.run.Snapshot.PreviousReport.Path), releasechange.PredecessorIdentityFile)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := releasechange.LoadVerifiedPredecessor(context.Background(), f.env.Artifacts, f.run); err == nil {
		t.Fatal("missing promised identity accepted for finding authority")
	}
	called := false
	err := withSchema3PredecessorIdentity(context.Background(), f.env, f.run, &previous, func(io.ReaderAt, int64) error { called = true; return nil })
	if err == nil || called {
		t.Fatal("missing promised identity accepted for sidecar publication")
	}
}

func TestSchema3PredecessorStreamSignedAbsence(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, false)
	called := false
	err := withSchema3PredecessorIdentity(context.Background(), f.env, f.run, &previous, func(reader io.ReaderAt, size int64) error {
		called = true
		if reader != nil || size != 0 {
			return fmt.Errorf("signed absence is not empty")
		}
		return nil
	})
	if err != nil || !called {
		t.Fatalf("signed absence: called=%v err=%v", called, err)
	}
	called = false
	if err = withSchema3PredecessorIdentity(context.Background(), f.env, f.run, nil, func(io.ReaderAt, int64) error { called = true; return nil }); err == nil || called {
		t.Fatal("unavailable predecessor accepted")
	}
}

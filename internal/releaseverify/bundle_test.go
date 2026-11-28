package releaseverify

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurrentBundle_AcceptsProofOnly(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "deploy", "testdata", "release-manifests", "law", "sigstore", "proof-only.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !currentBundle(data) {
		t.Fatal("rejected proof-only v0.3 bundle")
	}
}

func TestCurrentBundle_RequiresPublishedShape(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "testdata", "release-manifests", "law", "sigstore")
	valid, err := os.ReadFile(filepath.Join(dir, "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !currentBundle(valid) {
		t.Fatal("rejected current bundle")
	}
	legacy, err := os.ReadFile(filepath.Join(dir, "spoofed-legacy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if currentBundle(legacy) {
		t.Fatal("accepted relabelled legacy bundle")
	}
}

func TestCurrentBundle_RejectsOversizedInteger(t *testing.T) {
	var obj map[string]any
	if err := json.Unmarshal(testBundle(t), &obj); err != nil {
		t.Fatal(err)
	}
	obj["verificationMaterial"].(map[string]any)["certificate"].(map[string]any)["extra"] = json.Number(strings.Repeat("1", 4301))
	data, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	if currentBundle(data) {
		t.Fatal("accepted oversized integer")
	}
}

func TestCurrentBundle_RejectsSchemaChanges(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"top-level extra", func(v map[string]any) { v["extra"] = true }},
		{"material extra", func(v map[string]any) { v["verificationMaterial"].(map[string]any)["extra"] = true }},
		{"certificate missing", func(v map[string]any) { delete(v["verificationMaterial"].(map[string]any), "certificate") }},
		{"signature wrong type", func(v map[string]any) { v["messageSignature"] = "invalid" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var obj map[string]any
			if err := json.Unmarshal(testBundle(t), &obj); err != nil {
				t.Fatal(err)
			}
			tc.mutate(obj)
			data, err := json.Marshal(obj)
			if err != nil {
				t.Fatal(err)
			}
			if currentBundle(data) {
				t.Fatal("accepted altered bundle schema")
			}
		})
	}
}

func TestBundleShape_ThreeReaderParity(t *testing.T) {
	mutations := []struct {
		mutate func(map[string]any)
		accept bool
	}{
		{func(v map[string]any) { v["extra"] = 1 }, false},
		{func(v map[string]any) { delete(v, "messageSignature") }, false},
		{func(v map[string]any) { v["verificationMaterial"].(map[string]any)["extra"] = 1 }, false},
		{func(v map[string]any) { delete(v["verificationMaterial"].(map[string]any), "certificate") }, false},
		{func(v map[string]any) {
			delete(v["verificationMaterial"].(map[string]any), "timestampVerificationData")
		}, true},
		{func(v map[string]any) {
			v["verificationMaterial"].(map[string]any)["timestampVerificationData"].(map[string]any)["extra"] = 1
		}, true},
		{func(v map[string]any) { v["verificationMaterial"].(map[string]any)["tlogEntries"] = []any{} }, true},
		{func(v map[string]any) {
			v["verificationMaterial"].(map[string]any)["tlogEntries"] = []any{map[string]any{}, map[string]any{}}
		}, true},
		{func(v map[string]any) { v["verificationMaterial"].(map[string]any)["tlogEntries"] = []any{"invalid"} }, false},
		{func(v map[string]any) {
			v["verificationMaterial"].(map[string]any)["tlogEntries"].([]any)[0].(map[string]any)["extra"] = 1
		}, true},
		{func(v map[string]any) {
			delete(v["verificationMaterial"].(map[string]any)["tlogEntries"].([]any)[0].(map[string]any), "inclusionProof")
		}, true},
		{func(v map[string]any) { v["messageSignature"].(map[string]any)["extra"] = 1 }, true},
		{func(v map[string]any) { delete(v["messageSignature"].(map[string]any), "messageDigest") }, true},
		{func(v map[string]any) { v["messageSignature"] = "invalid" }, false},
	}
	var base map[string]any
	if err := json.Unmarshal(testBundle(t), &base); err != nil {
		t.Fatal(err)
	}
	cases := []map[string]any{base}
	wanted := []bool{true}
	for _, mutation := range mutations {
		var obj map[string]any
		if err := json.Unmarshal(testBundle(t), &obj); err != nil {
			t.Fatal(err)
		}
		mutation.mutate(obj)
		cases = append(cases, obj)
		wanted = append(wanted, mutation.accept)
	}
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys
from pathlib import Path
root=Path(sys.argv[1]);sys.path[:0]=[str(root/'deploy/github'),str(root/'deploy/host')]
from signing import bundle_shape as signing
from updater.deploy_corpus_verify import bundle_shape as host
print(json.dumps([[signing(v),host(v)] for v in json.load(sys.stdin)]))`
	cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bundle shape readers failed: %v: %s", err, out)
	}
	var decisions [][]bool
	if err = json.Unmarshal(out, &decisions); err != nil {
		t.Fatal(err)
	}
	if len(decisions) != len(cases) {
		t.Fatal("missing Python shape decisions")
	}
	for i, obj := range cases {
		data, marshalErr := json.Marshal(obj)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		want := wanted[i]
		if currentBundle(data) != want || len(decisions[i]) != 2 || decisions[i][0] != want || decisions[i][1] != want {
			t.Fatalf("bundle shape case %d differs: %v", i, decisions[i])
		}
	}
}

func TestVerify_RejectsLegacyBundle(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(root, []byte("root"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bundle := range []string{`{}`, `{"mediaType":"application/vnd.dev.sigstore.bundle.v0.1+json"}`, `{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","mediaType":"bad"}`} {
		called := false
		_, err := verify(context.Background(), Law, "vn", "20990101_1", testManifest(t), []byte(bundle), root, func(string) (string, error) { called = true; return "", nil }, func(context.Context, string, []string, []byte, []string) error { return nil })
		if err == nil || called {
			t.Fatal("legacy or ambiguous bundle accepted")
		}
	}
}

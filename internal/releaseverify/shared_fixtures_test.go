package releaseverify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

type fixtureDecision struct {
	Accept  bool   `json:"accept"`
	Country string `json:"country"`
	Rel     string `json:"rel"`
	SHA256  string `json:"sha256"`
}
type readerDecision struct {
	Accept bool   `json:"accept"`
	SHA256 string `json:"sha256"`
}

func TestSharedLawFixtures_ReaderParity(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "deploy/testdata/release-manifests/law")
	raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]fixtureDecision
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	script := `import hashlib,json,sys
from pathlib import Path
root=Path(sys.argv[1]); sys.path[:0]=[str(root/'deploy/github'),str(root/'deploy/host')]
from corpus_manifest import read_manifest
from updater.deploy_corpus_verify import manifest
from updater.deploy_verify import policy
folder=root/'deploy/testdata/release-manifests/law'; cases=json.loads((folder/'expected.json').read_bytes()); rules=policy(root/'deploy/host/deploy-policy.json'); result={}
for name in cases:
 data=(folder/name).read_bytes(); row=[]
 for reader in (read_manifest,lambda b:manifest(b,rules)):
  try:
   reader(data); row.append({'accept':True,'sha256':hashlib.sha256(data).hexdigest()})
  except ValueError:
   row.append({'accept':False,'sha256':''})
 result[name]=row
print(json.dumps(result))`
	cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python readers failed: %v: %s", err, output)
	}
	var readers map[string][]readerDecision
	if err = json.Unmarshal(output, &readers); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() {
			if entry.Name() != "sigstore" {
				t.Fatalf("unexpected fixture directory %s", entry.Name())
			}
			continue
		}
		if entry.Name() != "expected.json" {
			actual[entry.Name()] = true
		}
	}
	wantNames := map[string]bool{}
	for name := range expected {
		wantNames[name] = true
	}
	if !reflect.DeepEqual(actual, wantNames) || len(readers) != len(expected) {
		t.Fatal("fixture set differs from decisions")
	}
	for name, want := range expected {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseManifest(data, Law, want.Country, want.Rel)
			got := readerDecision{Accept: err == nil}
			if got.Accept {
				sum := sha256.Sum256(data)
				got.SHA256 = hex.EncodeToString(sum[:])
			}
			target := readerDecision{Accept: want.Accept, SHA256: want.SHA256}
			if got != target {
				t.Errorf("Go decision %+v, want %+v", got, target)
			}
			if !reflect.DeepEqual(readers[name], []readerDecision{target, target}) {
				t.Errorf("Python decisions %+v, want %+v", readers[name], target)
			}
		})
	}
}

func TestSharedFrameworksFixtures_ReaderParity(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "deploy/testdata/release-manifests/frameworks")
	raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]fixtureDecision
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	script := `import hashlib,json,sys
from pathlib import Path
root=Path(sys.argv[1]); sys.path[:0]=[str(root/'deploy/github'),str(root/'deploy/host')]
from frameworks_manifest import read_manifest
from updater.deploy_frameworks_verify import manifest
from updater.deploy_verify import policy
folder=root/'deploy/testdata/release-manifests/frameworks'; cases=json.loads((folder/'expected.json').read_bytes()); rules=policy(root/'deploy/host/deploy-policy.json'); result={}
for name in cases:
 data=(folder/name).read_bytes(); row=[]
 for reader in (read_manifest,lambda b:manifest(b,rules)):
  try:
   reader(data); row.append({'accept':True,'sha256':hashlib.sha256(data).hexdigest()})
  except ValueError:
   row.append({'accept':False,'sha256':''})
 result[name]=row
print(json.dumps(result))`
	cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python readers failed: %v: %s", err, output)
	}
	var readers map[string][]readerDecision
	if err = json.Unmarshal(output, &readers); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() {
			if entry.Name() != "sigstore" {
				t.Fatalf("unexpected fixture directory %s", entry.Name())
			}
			continue
		}
		if entry.Name() != "expected.json" {
			actual[entry.Name()] = true
		}
	}
	wantNames := map[string]bool{}
	for name := range expected {
		wantNames[name] = true
	}
	if !reflect.DeepEqual(actual, wantNames) || len(readers) != len(expected) {
		t.Fatal("fixture set differs from decisions")
	}
	for name, want := range expected {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseManifest(data, Frameworks, "", want.Rel)
			got := readerDecision{Accept: err == nil}
			if got.Accept {
				sum := sha256.Sum256(data)
				got.SHA256 = hex.EncodeToString(sum[:])
			}
			target := readerDecision{Accept: want.Accept, SHA256: want.SHA256}
			if got != target {
				t.Errorf("Go decision %+v, want %+v", got, target)
			}
			if !reflect.DeepEqual(readers[name], []readerDecision{target, target}) {
				t.Errorf("Python decisions %+v, want %+v", readers[name], target)
			}
		})
	}
}

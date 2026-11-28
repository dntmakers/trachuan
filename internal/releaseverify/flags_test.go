package releaseverify

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestFlags_MatchSigningRunner(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys
from pathlib import Path
root=Path(sys.argv[1]);sys.path.insert(0,str(root/'deploy/github'))
import signing
signing.subprocess.run=lambda args,**kwargs:print(json.dumps(args))
signing.verify('manifest.json',root/'deploy/testdata/release-manifests/law/sigstore/valid.json','dntmakers/trachuan','corpus-release.yml','refs/heads/main','` + strings.Repeat("a", 40) + `')`
	out, err := exec.Command("python3", "-I", "-B", "-c", script, root).Output()
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	if err = json.Unmarshal(out, &args); err != nil {
		t.Fatal(err)
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	want := certificateFlags(p, "dntmakers/trachuan", strings.Repeat("a", 40))
	if len(args) != len(want)+5 {
		t.Fatalf("unexpected runner args %q", args)
	}
	got := append([]string(nil), args[4:len(args)-1]...)
	if got[0] != "--certificate-identity" || want[1] != "^"+regexp.QuoteMeta(got[1])+"$" {
		t.Fatal("runner identity does not match anchored policy")
	}
	got[0], got[1] = want[0], want[1]
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("signing runner flags mismatch: %q != %q", got, want)
	}
}

func TestFlags_MatchHostPython(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys; sys.path.insert(0,sys.argv[1]); from deploy.host.updater.deploy_verify import policy,flags; p=policy(sys.argv[1]+"/deploy/host/deploy-policy.json"); print(json.dumps(flags(p,"corpus","dntmakers/trachuan","refs/heads/main","` + strings.Repeat("a", 40) + `")))`
	out, err := exec.Command("python3", "-I", "-B", "-c", script, root).Output()
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	if decodeErr := json.Unmarshal(out, &expected); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	got := certificateFlags(p, "dntmakers/trachuan", strings.Repeat("a", 40))
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("flags mismatch: %q != %q", got, expected)
	}
}

package lawreview

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/pgrestore"
)

func TestLawTOC_MatchesHostCases(t *testing.T) {
	base := "1; 0 0 EXTENSION - vector \n2; 0 0 COMMENT - EXTENSION vector \n3; 0 0 EXTENSION - ltree \n4; 0 0 TABLE public document activator\n"
	cases := []string{base, "malformed\n", base + "5; 0 0 COMMENT - EXTENSION \n", base + "5; 0 0 ROW SECURITY public document activator\n", base + "5; 0 0 FUNCTION public evil() activator\n", base + "5; 0 0 EVENT TRIGGER - evil activator\n", base + "5; 0 0 EXTENSION - plpython3u\n", base + "5; 0 0 PROCEDURE public evil() activator\n", base + "6; 0 0 EXTENSION - vector\n", "1; 0 0 EXTENSION - vector\n"}
	for _, kind := range []string{"SCHEMA ", "TABLE ", "TABLE DATA ", "SEQUENCE ", "SEQUENCE SET ", "SEQUENCE OWNED BY ", "DEFAULT ", "CONSTRAINT ", "FK CONSTRAINT ", "INDEX ", "INDEX ATTACH ", "STATISTICS ", "COMMENT ", "ACL ", "DEFAULT ACL ", "ENCODING ", "STDSTRINGS ", "SEARCHPATH "} {
		cases = append(cases, base+"5; 0 0 "+kind+"public value activator\n")
	}
	cases = append(cases, base+"6; 1262 1 DATABASE - corpus owner\n7; 1262 1 DATABASE PROPERTIES - corpus owner\n")
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test path unavailable")
	}
	host := filepath.Join(filepath.Dir(file), "..", "..", "deploy", "host")
	script := `import json,sys;sys.path.insert(0,sys.argv[1]);from updater.deploy_corpus_verify import toc
for text in json.load(sys.stdin):
 try: print(json.dumps({'value':toc(text,['vector','ltree'])}))
 except ValueError: print(json.dumps({'error':True}))`
	cmd := exec.Command("python3", "-I", "-c", script, host)
	cmd.Stdin = bytes.NewReader(input)
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(output))
	for i, text := range cases {
		var hostResult struct {
			Value string `json:"value"`
			Error bool   `json:"error"`
		}
		if err = dec.Decode(&hostResult); err != nil {
			t.Fatal(err)
		}
		got, filterErr := pgrestore.FilterLaw(text, map[string]string{"vector": "1", "ltree": "1"})
		if (filterErr != nil) != hostResult.Error || (filterErr == nil && got != hostResult.Value) {
			t.Errorf("case %d: Go=%q %v host=%+v", i, got, filterErr, hostResult)
		}
	}
}

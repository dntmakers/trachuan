package ocr

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

var (
	approvalPDF   = strings.Repeat("a", 64)
	approvalPages = strings.Repeat("b", 64)
)

func approvalRegistry() *registry.Registry {
	ocr := &registry.OCR{SchemaVersion: 2, Source: "alpha.pdf"}
	return &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{
		{Code: "alpha", Version: "1", Parser: "invented", OCR: ocr, Files: []registry.File{{Path: "alpha.pdf", SHA256: approvalPDF, Role: "text", Format: "pdf"}}},
		{Code: "beta", Version: "1", Parser: "plain", Files: []registry.File{{Path: "beta.json", SHA256: strings.Repeat("c", 64), Role: "catalog", Format: "json"}}},
	}}
}

func approvalYAML(entries ...parserApproval) []byte {
	if len(entries) == 0 {
		return []byte("schema_version: 1\napprovals: []\n")
	}
	out := "schema_version: 1\napprovals:\n"
	for _, e := range entries {
		out += fmt.Sprintf("  - code: %s\n    version: '%s'\n    pdf_sha256: %s\n    pages_sha256: %s\n", e.Code, e.Version, e.PDFSHA256, e.PagesSHA256)
	}
	return []byte(out)
}

func approvalFor(code, version, pdf, pages string) parserApproval {
	return parserApproval{Code: code, Version: version, PDFSHA256: pdf, PagesSHA256: pages}
}

func TestParseApprovals_Valid(t *testing.T) {
	reg := approvalRegistry()
	got, err := parseApprovals(approvalYAML(), reg)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty approvals: %v %v", got, err)
	}
	alpha, beta := approvalFor("alpha", "1", approvalPDF, approvalPages), approvalFor("beta", "1", approvalPDF, approvalPages)
	got, err = parseApprovals(approvalYAML(alpha, beta), reg)
	want := map[EditionKey]parserApproval{{Code: "alpha", Version: "1"}: alpha, {Code: "beta", Version: "1"}: beta}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("approvals %v %v", got, err)
	}
	policy, err := approvalPolicy(reg, nil)
	if err != nil || policy.legacy || policy.approvals != nil {
		t.Fatalf("absent file policy %+v %v", policy, err)
	}
}

func TestParseApprovals_Malformed(t *testing.T) {
	t.Parallel()
	reg := approvalRegistry()
	good := approvalFor("alpha", "1", approvalPDF, approvalPages)
	valid := string(approvalYAML(good))
	large := append([]byte("schema_version: 1\napprovals: []\n#"), bytes.Repeat([]byte("x"), 16*1024*1024)...)
	for name, data := range map[string][]byte{
		"empty file":                    nil,
		"blank document":                []byte("\n"),
		"schema version 2":              []byte("schema_version: 2\napprovals: []\n"),
		"string schema version":         []byte("schema_version: '1'\napprovals: []\n"),
		"missing approvals":             []byte("schema_version: 1\n"),
		"null approvals":                []byte("schema_version: 1\napprovals:\n"),
		"extra root field":              []byte("schema_version: 1\napprovals: []\nextra: 1\n"),
		"duplicate root field":          []byte("schema_version: 1\nschema_version: 1\napprovals: []\n"),
		"extra entry field":             []byte(valid + "    note: x\n"),
		"missing entry field":           []byte("schema_version: 1\napprovals:\n  - code: alpha\n    version: '1'\n    pdf_sha256: " + approvalPDF + "\n"),
		"integer version":               []byte(strings.Replace(valid, "version: '1'", "version: 1", 1)),
		"uppercase PDF digest":          approvalYAML(approvalFor("alpha", "1", strings.ToUpper(approvalPDF), approvalPages)),
		"short page digest":             approvalYAML(approvalFor("alpha", "1", approvalPDF, approvalPages[1:])),
		"unregistered edition":          approvalYAML(good, approvalFor("missing", "1", approvalPDF, approvalPages)),
		"duplicate edition":             approvalYAML(good, good),
		"malformed out-of-scope entry":  approvalYAML(good, approvalFor("beta", "1", "x", approvalPages)),
		"second document":               []byte(valid + "---\n" + valid),
		"anchor":                        []byte("schema_version: 1\napprovals: &a []\n"),
		"tagged value":                  []byte("schema_version: !!int 1\napprovals: []\n"),
		"invalid UTF-8":                 append([]byte(valid), 0xff),
		"over sixteen MiB":              large,
		"sequence root":                 []byte("- schema_version: 1\n"),
		"approval entry is not mapping": []byte("schema_version: 1\napprovals:\n  - alpha\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseApprovals(data, reg); err == nil {
				t.Fatal("accepted malformed approvals")
			}
			if data != nil {
				if _, err := approvalPolicy(reg, data); err == nil || !strings.Contains(err.Error(), "parse OCR approvals") {
					t.Fatalf("policy error %v", err)
				}
			}
		})
	}
	if _, err := parseApprovals(approvalYAML(), nil); err == nil {
		t.Fatal("accepted approvals without a registry")
	}
	bound := append([]byte("schema_version: 1\napprovals: []\n#"), bytes.Repeat([]byte("x"), 16*1024*1024-len("schema_version: 1\napprovals: []\n#"))...)
	if _, err := parseApprovals(bound, reg); err != nil {
		t.Fatalf("refused approvals at the size bound: %v", err)
	}
}

func TestParserInput_ExactApproval(t *testing.T) {
	reg := approvalRegistry()
	edition := reg.Frameworks[0]
	admitted := GateDecision{Admitted: true, Flagged: true, Pages: []string{"first", "", "third"}, PagesSHA256: approvalPages}
	approved := parserInputPolicy{approvals: map[EditionKey]parserApproval{{Code: "alpha", Version: "1"}: approvalFor("alpha", "1", approvalPDF, approvalPages)}}
	if got := parserInput(approved, edition, admitted, parse.Default()); !reflect.DeepEqual(got, admitted) {
		t.Fatalf("approved input %+v", got)
	}
	corrected := admitted
	corrected.Corrected = true
	if got := parserInput(approved, edition, corrected, parse.Default()); !reflect.DeepEqual(got, corrected) {
		t.Fatalf("approved corrected input %+v", got)
	}
	otherEdition := edition
	otherEdition.Version = "2"
	otherPDF := edition
	otherPDF.Files = []registry.File{{Path: "alpha.pdf", SHA256: strings.Repeat("d", 64), Role: "text", Format: "pdf"}}
	otherPages := admitted
	otherPages.PagesSHA256 = strings.Repeat("e", 64)
	unproved := admitted
	unproved.PagesSHA256 = ""
	for name, tc := range map[string]struct {
		policy   parserInputPolicy
		edition  registry.Framework
		decision GateDecision
	}{
		"absent file":         {parserInputPolicy{}, edition, admitted},
		"absent entry":        {parserInputPolicy{approvals: map[EditionKey]parserApproval{{Code: "beta", Version: "1"}: approvalFor("beta", "1", approvalPDF, approvalPages)}}, edition, admitted},
		"another edition":     {approved, otherEdition, admitted},
		"another PDF digest":  {approved, otherPDF, admitted},
		"another page stream": {approved, edition, otherPages},
		"unproved stream":     {approved, edition, unproved},
		"gate blocked":        {approved, edition, GateDecision{Pages: []string{"x"}, PagesSHA256: approvalPages}},
		"legacy gate blocked": {parserInputPolicy{legacy: true}, edition, GateDecision{Pages: []string{"x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := parserInput(tc.policy, tc.edition, tc.decision, parse.Default()); !reflect.DeepEqual(got, GateDecision{}) {
				t.Fatalf("blocked input %+v", got)
			}
		})
	}
	if got := parserInput(parserInputPolicy{legacy: true}, edition, otherPages, parse.Default()); !reflect.DeepEqual(got, otherPages) {
		t.Fatalf("legacy selection input %+v", got)
	}
	decisions := map[EditionKey]GateDecision{{Code: "alpha", Version: "1"}: admitted}
	got, err := parserInputs(parserInputPolicy{}, reg, decisions)
	if err != nil || !reflect.DeepEqual(got, map[EditionKey]GateDecision{{Code: "alpha", Version: "1"}: {}}) {
		t.Fatalf("unapproved inputs %+v %v", got, err)
	}
	if _, err = parserInputs(approved, reg, map[EditionKey]GateDecision{{Code: "missing", Version: "1"}: admitted}); err == nil {
		t.Fatal("accepted a decision for an unregistered edition")
	}
}

func TestReadLocalApprovals(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "trachuan"), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := readLocalApprovals(root)
	if err != nil || data != nil {
		t.Fatalf("absent approvals: %q %v", data, err)
	}
	name := filepath.Join(root, "trachuan", "ocr-approvals.yaml")
	want := approvalYAML()
	if err = os.WriteFile(name, want, 0600); err != nil {
		t.Fatal(err)
	}
	if data, err = readLocalApprovals(root); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("approvals: %q %v", data, err)
	}
	if err = os.WriteFile(name, bytes.Repeat([]byte(" "), 16*1024*1024+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readLocalApprovals(root); err == nil {
		t.Fatal("accepted oversized approvals")
	}
	if err = os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = readLocalApprovals(root); err == nil {
		t.Fatal("accepted a non-regular approval file")
	}
}

func TestCapture_ValidatesSealedApprovals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	out, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(out, 0700); err != nil {
		t.Fatal(err)
	}
	request := build.OCRCaptureRequest{Table: parse.Default(), Registry: []byte(captureRegistry()), Work: t.TempDir(), Output: out, Selection: 2, Approvals: []byte("schema_version: 1\napprovals: []\nextra: 1\n")}
	if _, err = captureRequest(context.Background(), request, nil); err == nil || !strings.Contains(err.Error(), "parse OCR approvals") {
		t.Fatalf("capture sealed malformed approvals: %v", err)
	}
	request.Approvals = []byte("schema_version: 1\napprovals:\n  - code: missing\n    version: '1'\n    pdf_sha256: " + approvalPDF + "\n    pages_sha256: " + approvalPages + "\n")
	if _, err = captureRequest(context.Background(), request, nil); err == nil {
		t.Fatal("capture sealed an approval for an unregistered edition")
	}
	request.Selection, request.Approvals = 1, approvalYAML()
	if _, err = captureRequest(context.Background(), request, nil); err == nil {
		t.Fatal("selection 1 capture accepted approvals")
	}
	request.Selection = 2
	if _, err = captureRequest(context.Background(), request, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(home, "Library")); !os.IsNotExist(err) {
		t.Fatalf("managed path accessed: %v", err)
	}
}

func TestPrivateFileMessages(t *testing.T) {
	reg := approvalRegistry()
	large := bytes.Repeat([]byte(" "), 16*1024*1024+1)
	for _, tc := range []struct {
		name, want string
		parse      func([]byte) error
	}{
		{"waiver size", "OCR waiver file too large", func(b []byte) error { _, err := parseWaivers(b, reg); return err }},
		{"approval size", "OCR approval file too large", func(b []byte) error { _, err := parseApprovals(b, reg); return err }},
	} {
		if err := tc.parse(large); err == nil || err.Error() != tc.want {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	for data, want := range map[string]string{
		"":                                      "invalid waiver document",
		"schema_version: 1\nwaivers: []\n---\n": "multiple or invalid waiver documents",
	} {
		if _, err := parseWaivers([]byte(data), reg); err == nil || err.Error() != want {
			t.Fatalf("waiver %q: %v want %q", data, err, want)
		}
	}
}

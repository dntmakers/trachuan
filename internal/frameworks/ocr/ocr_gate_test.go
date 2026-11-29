package ocr

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGateDecision_Checks(t *testing.T) {
	binding := waiverBinding{Code: "test", Version: "1", PDFSHA256: strings.Repeat("a", 64), CheckManifestSHA256: strings.Repeat("b", 64)}
	finding := checkFinding{Page: 1, Kind: "article_label", OCR: "a", PDF: "b", AffectsStructure: "yes"}
	digest, err := findingDigest(finding)
	if err != nil {
		t.Fatal(err)
	}
	waiver := &waiverFile{Waivers: []waiverEdition{{Code: binding.Code, Version: binding.Version, PDFSHA256: binding.PDFSHA256, CheckManifestSHA256: binding.CheckManifestSHA256, Findings: []waiverFinding{{FindingSHA256: digest, PageReading: "reading", Rationale: "reason"}}}}}
	stale := &waiverFile{Waivers: []waiverEdition{{Code: binding.Code, Version: binding.Version, PDFSHA256: strings.Repeat("c", 64), CheckManifestSHA256: binding.CheckManifestSHA256}}}
	cases := []struct {
		name                       string
		verdict                    string
		findings                   []checkFinding
		waiver                     *waiverFile
		vision                     bool
		admitted, flagged, wantErr bool
	}{
		{name: "clean", verdict: "clean", vision: true, admitted: true},
		{name: "nonstructural", verdict: "flagged", findings: []checkFinding{{Page: 1, Kind: "other"}}, vision: true, admitted: true, flagged: true},
		{name: "structural", verdict: "flagged", findings: []checkFinding{finding}, vision: true},
		{name: "waived", verdict: "flagged", findings: []checkFinding{finding}, waiver: waiver, vision: true, admitted: true, flagged: true},
		{name: "rejected", verdict: "rejected", findings: []checkFinding{finding}, waiver: waiver, vision: true},
		{name: "stale", verdict: "flagged", findings: []checkFinding{finding}, waiver: stale, vision: true},
		{name: "bad coverage", verdict: "clean", waiver: waiver, vision: true, wantErr: true},
		{name: "missing vision", verdict: "clean"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			check := &boundCheck{binding: binding, result: &validatedCheck{Verdict: tc.verdict, Findings: tc.findings, Coverage: []checkCoverage{{Page: 1, Readable: true}, {Page: 2, Readable: true}}}}
			decision, err := gateDecision(check, []bundlePage{{Text: "first"}, {Text: ""}}, tc.waiver, tc.vision)
			if (err != nil) != tc.wantErr || decision.Admitted != tc.admitted || decision.Flagged != tc.flagged {
				t.Fatalf("decision %+v, error %v", decision, err)
			}
			if tc.admitted && (len(decision.Pages) != 2 || decision.Pages[0] != "first" || decision.Pages[1] != "") {
				t.Fatalf("pages %+v", decision.Pages)
			}
		})
	}
}

func TestReadLocalWaivers(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "trachuan"), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := readLocalWaivers(root)
	if err != nil || data != nil {
		t.Fatalf("absent waiver: %q %v", data, err)
	}
	name := filepath.Join(root, "trachuan", "ocr-waivers.yaml")
	want := []byte("schema_version: 1\nwaivers: []\n")
	if err = os.WriteFile(name, want, 0600); err != nil {
		t.Fatal(err)
	}
	data, err = readLocalWaivers(root)
	if err != nil || !bytes.Equal(data, want) {
		t.Fatalf("waiver: %q %v", data, err)
	}
	large := bytes.Repeat([]byte(" "), 16*1024*1024)
	if err = os.WriteFile(name, large, 0600); err != nil {
		t.Fatal(err)
	}
	data, err = readLocalWaivers(root)
	if err != nil || !bytes.Equal(data, large) {
		t.Fatalf("waiver at bound: %v", err)
	}
	if err = os.WriteFile(name, append(large, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readLocalWaivers(root); err == nil {
		t.Fatal("accepted oversized waiver")
	}
	if err = os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = readLocalWaivers(root); err == nil {
		t.Fatal("accepted non-regular waiver")
	}
}

package ocr

import (
	"strings"
	"testing"
)

func TestVisionManifest_Canonical(t *testing.T) {
	h := strings.Repeat("a", 64)
	ref := fileReference{SHA256: h, Size: 1}
	prefix := ledgerPrefix{LedgerID: strings.Repeat("b", 32), Sequence: 0, SHA256: h}
	v := visionManifest{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: h, Recipe: ref, TermsID: "terms", TermsSHA256: h, Ledger: prefix, Pages: ref, Images: []fileReference{ref}}
	want := `{"schema_version":1,"code":"example","version":"1","pdf_sha256":"` + h + `","recipe":{"sha256":"` + h + `","size":1},"terms_id":"terms","terms_sha256":"` + h + `","ledger":{"ledger_id":"` + strings.Repeat("b", 32) + `","sequence":0,"sha256":"` + h + `"},"pages":{"sha256":"` + h + `","size":1},"images":[{"sha256":"` + h + `","size":1}]}`
	data, digest, err := encodeVisionManifest(v)
	if err != nil || string(data) != want || digest != "bea8fe803459d77b5ace7042378994b69a31ab62dd8bfbe45de939506a220657" {
		t.Fatalf("manifest = %q, %q, %v", data, digest, err)
	}
	decoded, err := decodeVisionManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := encodeVisionManifest(decoded)
	if err != nil || string(again) != want {
		t.Fatal("round trip failed")
	}
	checkBadManifest(t, want, func(b []byte) error { _, err := decodeVisionManifest(b); return err })
}

func TestCheckManifest_Canonical(t *testing.T) {
	h := strings.Repeat("a", 64)
	ref := fileReference{SHA256: h, Size: 1}
	prefix := ledgerPrefix{LedgerID: strings.Repeat("b", 32), Sequence: 0, SHA256: h}
	v := checkManifest{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: h, VisionManifestSHA256: h, Recipe: ref, TermsID: "terms", TermsSHA256: h, Ledger: prefix, Evidence: ref}
	want := `{"schema_version":1,"code":"example","version":"1","pdf_sha256":"` + h + `","vision_manifest_sha256":"` + h + `","recipe":{"sha256":"` + h + `","size":1},"terms_id":"terms","terms_sha256":"` + h + `","ledger":{"ledger_id":"` + strings.Repeat("b", 32) + `","sequence":0,"sha256":"` + h + `"},"evidence":{"sha256":"` + h + `","size":1}}`
	data, digest, err := encodeCheckManifest(v)
	if err != nil || string(data) != want || digest != "1b2d956e077d9f01a54694a62d86294e638a6b6ffe923ef8ab275c0e57b5f1c7" {
		t.Fatalf("manifest = %q, %q, %v", data, digest, err)
	}
	decoded, err := decodeCheckManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := encodeCheckManifest(decoded)
	if err != nil || string(again) != want {
		t.Fatal("round trip failed")
	}
	checkBadManifest(t, want, func(b []byte) error { _, err := decodeCheckManifest(b); return err })
}

func checkBadManifest(t *testing.T, want string, decode func([]byte) error) {
	t.Helper()
	for name, bad := range map[string]string{
		"unknown":          strings.Replace(want, `"schema_version":1`, `"extra":1,"schema_version":1`, 1),
		"duplicate":        strings.Replace(want, `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1),
		"null":             strings.Replace(want, `"code":"example"`, `"code":null`, 1),
		"wrong type":       strings.Replace(want, `"schema_version":1`, `"schema_version":"1"`, 1),
		"missing":          strings.Replace(want, `"schema_version":1,`, ``, 1),
		"version":          strings.Replace(want, `"schema_version":1`, `"schema_version":2`, 1),
		"newline":          want + "\n",
		"nested duplicate": strings.Replace(want, `"size":1`, `"size":1,"size":1`, 1),
		"surrogate":        strings.Replace(want, `"example"`, `"\ud800"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if decode([]byte(bad)) == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}

package ocr

import (
	"strings"
	"testing"
)

func TestVisionManifest_Canonical(t *testing.T) {
	h := func(c string) string { return strings.Repeat(c, 64) }
	ref := func(c string, size int64) fileReference { return fileReference{SHA256: h(c), Size: size} }
	prefix := ledgerPrefix{LedgerID: strings.Repeat("1", 32), Sequence: 2, SHA256: h("d")}
	v := visionManifest{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: h("a"), Recipe: ref("b", 1), TermsID: "terms", TermsSHA256: h("c"), Ledger: prefix, Pages: ref("e", 2), Images: []fileReference{ref("f", 3), ref("0", 4)}}
	want := `{"schema_version":1,"code":"example","version":"1","pdf_sha256":"` + h("a") + `","recipe":{"sha256":"` + h("b") + `","size":1},"terms_id":"terms","terms_sha256":"` + h("c") + `","ledger":{"ledger_id":"` + strings.Repeat("1", 32) + `","sequence":2,"sha256":"` + h("d") + `"},"pages":{"sha256":"` + h("e") + `","size":2},"images":[{"sha256":"` + h("f") + `","size":3},{"sha256":"` + h("0") + `","size":4}]}`
	data, digest, err := encodeVisionManifest(v)
	if err != nil || string(data) != want || digest != "70b5b49fac5fa68e4fddf52e38715300b4add6ca187d9de15c113d54c55d2252" {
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
	h := func(c string) string { return strings.Repeat(c, 64) }
	ref := func(c string, size int64) fileReference { return fileReference{SHA256: h(c), Size: size} }
	prefix := ledgerPrefix{LedgerID: strings.Repeat("1", 32), Sequence: 2, SHA256: h("e")}
	v := checkManifest{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: h("a"), VisionManifestSHA256: h("b"), Recipe: ref("c", 1), TermsID: "terms", TermsSHA256: h("d"), Ledger: prefix, Evidence: ref("f", 2)}
	want := `{"schema_version":1,"code":"example","version":"1","pdf_sha256":"` + h("a") + `","vision_manifest_sha256":"` + h("b") + `","recipe":{"sha256":"` + h("c") + `","size":1},"terms_id":"terms","terms_sha256":"` + h("d") + `","ledger":{"ledger_id":"` + strings.Repeat("1", 32) + `","sequence":2,"sha256":"` + h("e") + `"},"evidence":{"sha256":"` + h("f") + `","size":2}}`
	data, digest, err := encodeCheckManifest(v)
	if err != nil || string(data) != want || digest != "3f5354fc8a7b713a7ad3cab37f33f56e37d2e99649b1cd75afccdfb78dd0b4da" {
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

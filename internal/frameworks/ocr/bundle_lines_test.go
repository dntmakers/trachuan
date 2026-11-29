package ocr

import (
	"strings"
	"testing"
)

func TestBundlePages_Canonical(t *testing.T) {
	h := strings.Repeat("a", 64)
	want := `{"page":1,"text":"synthetic","image_sha256":"` + h + `"}` + "\n"
	data, digest, err := encodeBundlePages([]bundlePage{{Page: 1, Text: "synthetic", ImageSHA256: h}})
	if err != nil || string(data) != want || digest != "c35715e0328e50b99dd76581003afb7006a40c7fe70e90ba16737f23ec175d33" {
		t.Fatalf("pages = %q, %q, %v", data, digest, err)
	}
	rows, err := decodeBundlePages(data)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := encodeBundlePages(rows)
	if err != nil || string(again) != want {
		t.Fatal("round trip failed")
	}
	for name, bad := range map[string]string{
		"unknown":    strings.Replace(want, `"page":1`, `"extra":1,"page":1`, 1),
		"duplicate":  strings.Replace(want, `"page":1`, `"page":1,"page":1`, 1),
		"null":       strings.Replace(want, `"text":"synthetic"`, `"text":null`, 1),
		"wrong type": strings.Replace(want, `"page":1`, `"page":"1"`, 1),
		"missing":    strings.Replace(want, `"page":1,`, ``, 1),
		"no LF":      strings.TrimSuffix(want, "\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeBundlePages([]byte(bad)); err == nil {
				t.Fatal("accepted invalid pages")
			}
		})
	}
}

func TestBundleSelection_Canonical(t *testing.T) {
	pdf, vision, checker := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	want := `{"schema_version":1,"code":"example","version":"1","pdf_sha256":"` + pdf + `","vision":{"status":"verified","manifest_sha256":"` + vision + `"},"checker":{"status":"verified","manifest_sha256":"` + checker + `"}}` + "\n"
	row := bundleSelection{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: pdf, Vision: bundleStatus{Status: "verified", ManifestSHA256: &vision}, Checker: bundleStatus{Status: "verified", ManifestSHA256: &checker}}
	data, digest, err := encodeBundleSelection([]bundleSelection{row})
	if err != nil || string(data) != want || digest != "7b3c15d5828d35f15575324724a4672fcb83e56467df2ae39a680e7b2aa9a267" {
		t.Fatalf("selection = %q, %q, %v", data, digest, err)
	}
	rows, err := decodeBundleSelection(data)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := encodeBundleSelection(rows)
	if err != nil || string(again) != want {
		t.Fatal("round trip failed")
	}
	for name, bad := range map[string]string{
		"unknown":    strings.Replace(want, `"schema_version":1`, `"extra":1,"schema_version":1`, 1),
		"duplicate":  strings.Replace(want, `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1),
		"null":       strings.Replace(want, `"code":"example"`, `"code":null`, 1),
		"wrong type": strings.Replace(want, `"schema_version":1`, `"schema_version":"1"`, 1),
		"missing":    strings.Replace(want, `"schema_version":1,`, ``, 1),
		"version":    strings.Replace(want, `"schema_version":1`, `"schema_version":2`, 1),
		"status":     strings.Replace(want, `"status":"verified"`, `"status":"missing"`, 1),
		"no LF":      strings.TrimSuffix(want, "\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeBundleSelection([]byte(bad)); err == nil {
				t.Fatal("accepted invalid selection")
			}
		})
	}
}

func TestBundlePages_InvalidInput(t *testing.T) {
	h := strings.Repeat("a", 64)
	for _, rows := range [][]bundlePage{
		{}, {{Page: 1, Text: "", ImageSHA256: h}}, {{Page: 1, Text: " \t \n", ImageSHA256: h}}, {{Page: 2, Text: "x", ImageSHA256: h}},
		{{Page: 1, Text: string([]byte{0xff}), ImageSHA256: h}},
	} {
		if _, _, err := encodeBundlePages(rows); err == nil {
			t.Fatal("accepted invalid pages")
		}
	}
	whitespace := `{"page":1,"text":" \t","image_sha256":"` + h + `"}` + "\n"
	if _, err := decodeBundlePages([]byte(whitespace)); err == nil {
		t.Fatal("accepted whitespace-only pages")
	}
	rows := []bundlePage{{Page: 1, Text: "", ImageSHA256: h}, {Page: 2, Text: "x", ImageSHA256: h}}
	data, _, err := encodeBundlePages(rows)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeBundlePages(data); err != nil {
		t.Fatal(err)
	}
}

func TestBundleSelection_InvalidInput(t *testing.T) {
	h := strings.Repeat("a", 64)
	base := bundleSelection{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: h, Vision: bundleStatus{Status: "missing"}, Checker: bundleStatus{Status: "invalid"}}
	if _, _, err := encodeBundleSelection([]bundleSelection{base, base}); err == nil {
		t.Fatal("accepted duplicate edition")
	}
	base.Vision.ManifestSHA256 = &h
	if _, _, err := encodeBundleSelection([]bundleSelection{base}); err == nil {
		t.Fatal("accepted digest for missing bundle")
	}
	if rows, err := decodeBundleSelection(nil); err != nil || len(rows) != 0 {
		t.Fatal("empty selection refused")
	}
}

func TestBundleSelection_SizeLimit(t *testing.T) {
	row := bundleSelection{SchemaVersion: 1, Code: strings.Repeat("a", 16*1024*1024), Version: "1", PDFSHA256: strings.Repeat("a", 64), Vision: bundleStatus{Status: "missing"}, Checker: bundleStatus{Status: "missing"}}
	if _, _, err := encodeBundleSelection([]bundleSelection{row}); err == nil {
		t.Fatal("accepted oversized selection for capture")
	}
}

func TestBundlePages_MatchImages(t *testing.T) {
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	rows := []bundlePage{{Page: 1, Text: "x", ImageSHA256: a}}
	manifest := visionManifest{Images: []fileReference{{SHA256: a, Size: 1}}}
	if err := validateBundlePageImages(rows, manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Images[0].SHA256 = b
	if err := validateBundlePageImages(rows, manifest); err == nil {
		t.Fatal("accepted mismatched image")
	}
	manifest.Images = nil
	if err := validateBundlePageImages(rows, manifest); err == nil {
		t.Fatal("accepted mismatched page count")
	}
}

func TestBundlePages_HTMLEscaping(t *testing.T) {
	h := strings.Repeat("a", 64)
	text := "Tiếng Việt <>&\n"
	want := `{"page":1,"text":"Tiếng Việt \u003c\u003e\u0026\n","image_sha256":"` + h + `"}` + "\n"
	data, digest, err := encodeBundlePages([]bundlePage{{Page: 1, Text: text, ImageSHA256: h}})
	if err != nil || string(data) != want || digest != "24a1341f29b253ddbe924e02d8b791b8ddd772abbacabfb9f6493c2779f35e50" {
		t.Fatalf("pages = %q, %q, %v", data, digest, err)
	}
	rows, err := decodeBundlePages(data)
	if err != nil || len(rows) != 1 || rows[0].Text != text {
		t.Fatalf("decoded pages = %#v, %v", rows, err)
	}
	alternative := strings.Replace(want, `\u003c\u003e\u0026`, `<>&`, 1)
	if _, err := decodeBundlePages([]byte(alternative)); err == nil {
		t.Fatal("accepted noncanonical HTML escaping")
	}
}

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
	h := strings.Repeat("a", 64)
	want := `{"schema_version":1,"code":"example","version":"1","pdf_sha256":"` + h + `","vision":{"status":"verified","manifest_sha256":"` + h + `"},"checker":{"status":"missing","manifest_sha256":null}}` + "\n"
	row := bundleSelection{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: h, Vision: bundleStatus{Status: "verified", ManifestSHA256: &h}, Checker: bundleStatus{Status: "missing"}}
	data, digest, err := encodeBundleSelection([]bundleSelection{row})
	if err != nil || string(data) != want || digest != "0b82ef53e7c6707ab722206fb53f40aac21873b9f79cb980120731ba075891d6" {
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
		"status":     strings.Replace(want, `"status":"missing"`, `"status":"verified"`, 1),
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
		{}, {{Page: 1, Text: "", ImageSHA256: h}}, {{Page: 2, Text: "x", ImageSHA256: h}},
		{{Page: 1, Text: string([]byte{0xff}), ImageSHA256: h}},
	} {
		if _, _, err := encodeBundlePages(rows); err == nil {
			t.Fatal("accepted invalid pages")
		}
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

package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentCheckManifest_Canonical(t *testing.T) {
	h := strings.Repeat("a", 64)
	ref := fileReference{SHA256: h, Size: 1}
	m := checkManifest{SchemaVersion: 2, Code: "code", Version: "1", PDFSHA256: h, VisionManifestSHA256: h, Recipe: ref, TermsID: "terms", TermsSHA256: h, Ledger: ledgerPrefix{LedgerID: strings.Repeat("a", 32), Sequence: 1, SHA256: h}, Evidence: ref, Batches: &ref, Replies: []fileReference{ref}}
	raw, _, err := encodeCheckManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `,"batches":{"sha256":`) || !strings.Contains(string(raw), `,"replies":[`) {
		t.Fatalf("missing fields: %s", raw)
	}
	decoded, err := decodeCheckManifest(raw)
	if err != nil || decoded.Batches == nil || len(decoded.Replies) != 1 {
		t.Fatalf("decode: %+v %v", decoded, err)
	}
	for _, mutate := range []func(*checkManifest){
		func(v *checkManifest) { v.Batches = nil }, func(v *checkManifest) { v.Replies = nil }, func(v *checkManifest) { v.Replies = []fileReference{} }, func(v *checkManifest) { v.Replies = []fileReference{{SHA256: "bad", Size: 1}} }, func(v *checkManifest) { v.SchemaVersion = 1 },
	} {
		bad := m
		mutate(&bad)
		if _, _, e := encodeCheckManifest(bad); e == nil {
			t.Errorf("accepted invalid manifest %+v", bad)
		}
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
}

func TestAgentCheckBundle_RoundTrip(t *testing.T) {
	s, work, v, _ := testBundleStore(t)
	recipe, _, recipeErr := encodeAgentCheckerRecipe()
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	evidence, batches, reply := []byte("evidence"), []byte("batches"), []byte("reply")
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	batchRef := ref(batches)
	manifest := checkManifest{SchemaVersion: 2, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: strings.Repeat("e", 64), Recipe: ref(recipe), TermsID: v.TermsID, TermsSHA256: v.TermsSHA256, Ledger: v.Ledger, Evidence: ref(evidence), Batches: &batchRef, Replies: []fileReference{ref(reply)}}
	raw, _, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"manifest.json": raw, "recipe.json": recipe, "check.json": evidence, "batches.json": batches, "replies/1.json": reply}
	key := strings.Repeat("d", 64)
	if err := s.publishBundle("check", key, files); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(work, "check", key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "ocr", "check", key, "replies", "1.json"), []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(work, "check", key); err == nil {
		t.Fatal("accepted changed reply")
	}
}

func TestAgentCheckBundle_RejectsDamagedMembers(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"missing", "extra", "link", "mode", "size", "digest", "batches"} {
		t.Run(name, func(t *testing.T) {
			s, work, v, _ := testBundleStore(t)
			recipe, _, recipeErr := encodeAgentCheckerRecipe()
			if recipeErr != nil {
				t.Fatal(recipeErr)
			}
			evidence, batches, reply := []byte("evidence"), []byte("batches"), []byte("reply")
			ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
			batchRef := ref(batches)
			manifest := checkManifest{SchemaVersion: 2, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: strings.Repeat("e", 64), Recipe: ref(recipe), TermsID: v.TermsID, TermsSHA256: v.TermsSHA256, Ledger: v.Ledger, Evidence: ref(evidence), Batches: &batchRef, Replies: []fileReference{ref(reply)}}
			raw, _, err := encodeCheckManifest(manifest)
			if err != nil {
				t.Fatal(err)
			}
			key := strings.Repeat("d", 64)
			if err = s.publishBundle("check", key, map[string][]byte{"manifest.json": raw, "recipe.json": recipe, "check.json": evidence, "batches.json": batches, "replies/1.json": reply}); err != nil {
				t.Fatal(err)
			}
			base := filepath.Join(work, "ocr", "check", key)
			target := filepath.Join(base, "replies", "1.json")
			switch name {
			case "missing":
				err = os.Remove(target)
			case "extra":
				err = os.WriteFile(filepath.Join(base, "replies", "2.json"), []byte("x"), 0600)
			case "link":
				if err = os.Remove(target); err == nil {
					err = os.Symlink(filepath.Join(base, "check.json"), target)
				}
			case "mode":
				err = os.Chmod(target, 0644)
			case "size":
				err = os.WriteFile(target, []byte("x"), 0600)
			case "digest":
				err = os.WriteFile(target, []byte("wrong"), 0600)
			case "batches":
				err = os.WriteFile(filepath.Join(base, "batches.json"), []byte("altered"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = readBundle(work, "check", key); err == nil {
				t.Fatal("accepted damaged bundle")
			}
		})
	}
}

func TestAgentCheckBundle_RejectsAPIRecipe(t *testing.T) {
	s, work, v, _ := testBundleStore(t)
	recipe, _, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	evidence, batches, reply := []byte("evidence"), []byte("batches"), []byte("reply")
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	br := ref(batches)
	m := checkManifest{SchemaVersion: 2, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: strings.Repeat("e", 64), Recipe: ref(recipe), TermsID: v.TermsID, TermsSHA256: v.TermsSHA256, Ledger: v.Ledger, Evidence: ref(evidence), Batches: &br, Replies: []fileReference{ref(reply)}}
	raw, _, err := encodeCheckManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("d", 64)
	if err = s.publishBundle("check", key, map[string][]byte{"manifest.json": raw, "recipe.json": recipe, "check.json": evidence, "batches.json": batches, "replies/1.json": reply}); err != nil {
		return
	}
	if _, err = readBundle(work, "check", key); err == nil {
		t.Fatal("accepted API recipe in agent manifest")
	}
}

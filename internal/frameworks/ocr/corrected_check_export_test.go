package ocr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCorrectedCheckExport_AllPagesWithCorrectedText(t *testing.T) {
	t.Parallel()
	texts := correctionTexts(10)
	texts[1] = ""
	f := newCorrectedFixtureFor(t, texts, correctionFindingPages())
	run := f.exportCheck(t)
	files := readTree(t, filepath.Join(f.work, "ocr", "agent", run))
	parsed, raw := f.checkBatches(t, run)
	recipe, recipeDigest, err := encodeCorrectedCheckRecipe()
	if err != nil {
		t.Fatal(err)
	}
	prefix := `{"schema_version":2,"run_id":"` + run + `","code":"` + f.code + `","version":"` + f.version + `","pdf_sha256":"` + f.vision.Vision.PDFSHA256 + `","corrected_manifest_sha256":"` + f.manifest + `","input_sha256":"`
	if !strings.HasPrefix(string(raw), prefix) || parsed.RecipeSHA256 != recipeDigest || parsed.TermsID != correctionTermsID || len(parsed.Batches) != 2 || len(parsed.Batches[0].Pages) != 8 || len(parsed.Batches[1].Pages) != 2 || parsed.Batches[1].Pages[1].PhysicalPage != 10 {
		t.Fatalf("unexpected batches: %s", raw)
	}
	expected := sha256.New()
	length := func(n int) {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		expected.Write(b[:])
	}
	length(len(texts))
	for i, text := range texts {
		if i != 1 {
			text = strings.Replace(text, "7", "8", 1)
		}
		length(len(f.jpegs[i]))
		expected.Write(f.jpegs[i])
		length(len(text))
		expected.Write([]byte(text))
	}
	if parsed.InputSHA256 != hex.EncodeToString(expected.Sum(nil)) || parsed.InputSHA256 == f.vision.InputSHA256 {
		t.Fatalf("input digest %s vision %s", parsed.InputSHA256, f.vision.InputSHA256)
	}
	want := map[string][]byte{"instruction.txt": []byte(Instruction), "schema.json": []byte(correctedCheckSchema), "recipe.json": recipe, "batches.json": raw, "edition.json": []byte(`{"code":"` + f.code + `","version":"` + f.version + `"}`)}
	for i, batch := range parsed.Batches {
		dir := "batches/" + strconv.Itoa(i+1) + "/"
		binding, e := encodeReplyBinding(run, "corrected_check", raw, i+1)
		if e != nil {
			t.Fatal(e)
		}
		want[dir+"binding.json"], want[dir+"reply.json"] = binding, []byte{}
		for j, page := range batch.Pages {
			text := strings.Replace(texts[page.PhysicalPage-1], "7", "8", 1)
			if page.PhysicalPage == 2 {
				text = texts[1]
			}
			want[dir+strconv.Itoa(j+1)+".txt"], want[dir+strconv.Itoa(j+1)+".jpg"] = []byte(text), f.jpegs[page.PhysicalPage-1]
		}
	}
	handoff := files["handoff.json"]
	delete(files, "handoff.json")
	if len(files) != len(want) {
		t.Fatalf("export files %d want %d", len(files), len(want))
	}
	for name, data := range want {
		if !bytes.Equal(files[name], data) {
			t.Fatalf("export member %s = %q want %q", name, files[name], data)
		}
	}
	var h agentHandoff
	if err = json.Unmarshal(handoff, &h); err != nil || h.Operation != "corrected_check" || h.RunID != run || h.InputManifestSHA256 != f.manifest || !slices.Equal(h.BatchPageCounts, []int{8, 2}) || h.OutputKey != nil || len(h.FailedBatches) != 0 {
		t.Fatalf("unexpected handoff %s: %v", handoff, err)
	}
	if hashLine([]byte(correctedCheckSchema)) != "0d1fb2c08c21ea24746861fbd164c7492953681c254f0ba171f02a5baa36f585" {
		t.Fatal("envelope schema changed")
	}
}

func TestCorrectedCheckExport_PinnedBriefMatchesDesign(t *testing.T) {
	design, err := os.ReadFile("../../../docs/design/frameworks-ocr-correction-dispatch.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(design, []byte("```text\n"+correctedCheckBrief+"\n```")) || hashLine([]byte(correctedCheckBrief)) != "74a88087fd4a91cbfa8234fd449b11805f54dfeae6b5e862399ed3aa673286ce" {
		t.Fatal("corrected checker brief differs from the design")
	}
}

func TestCorrectedCheckExport_RefusesOtherReadings(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	for name, tc := range map[string]struct {
		operation, input string
		at               time.Time
	}{
		"vision manifest":    {"corrected_check", hashLine(f.vision.Manifest), f.at},
		"source check":       {"corrected_check", f.source, f.at},
		"correction request": {"correction", f.manifest, f.at},
		"terms not open":     {"corrected_check", f.manifest, time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)},
		"terms expired":      {"corrected_check", f.manifest, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(name, func(t *testing.T) {
			handoff := f.request(t, tc.operation, tc.input)
			if _, _, err := exportCorrectedCheckLocked(context.Background(), f.l, f.reg, f.code, f.version, handoff, f.opts, tc.at); err == nil {
				t.Fatal("exported a check for another reading")
			}
			if entries, err := os.ReadDir(filepath.Join(f.work, "ocr", "agent")); err == nil && len(entries) != 0 {
				t.Fatalf("refused export left files: %v", entries)
			}
		})
	}
}

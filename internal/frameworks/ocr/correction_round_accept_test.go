package ocr

import (
	"bytes"
	"testing"
)

func TestCorrectionRounds_AcceptancePublishesSelectedDepth(t *testing.T) {
	t.Parallel()
	f := newRoundFixture(t)
	r := f.twoRounds(t)
	s := f.sealCorrection(t, nil)
	want := f.parseStream(t, s)
	path, err := agentBundlePath(f.l, r.second)
	if err != nil {
		t.Fatal(err)
	}
	second, err := readCorrectedBundleDirectory(path, nil)
	if err != nil || second.manifest.PagesSHA256 != hashLine(want) {
		t.Fatalf("round two page digest differs from parse: %v", err)
	}
	run, err := f.accept(t, f.acceptanceRegistry(), nil)
	if err != nil {
		t.Fatal(err)
	}
	files := acceptanceTree(t, f.work, run)
	if len(files) != 2 || !bytes.Equal(files["resolved-pages.jsonl"], want) {
		t.Fatalf("resolved reading %q, want %q", files["resolved-pages.jsonl"], want)
	}
	expected := acceptanceJSON(f.code, f.version, f.vision.Vision.PDFSHA256, r.secondReading, r.secondCheck, "clean", true, hashLine(want))
	if string(files["decision.json"]) != expected {
		t.Fatalf("decision %s\nwant %s", files["decision.json"], expected)
	}
}

package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *roundFixture) otherEdition(t *testing.T) *roundFixture {
	t.Helper()
	s, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	v := f.vision.Vision
	v.Code = "other"
	e := f.publishEdition(t, s, v, map[string][]byte{}, roundTexts(), strings.Repeat("4", 32), "date", []int{1})
	other := *f.correctionFixture
	other.code, other.vision, other.visionKey, other.source, other.reg = "other", e.vision, e.visionKey, e.source, f.acceptanceRegistry()
	return &roundFixture{correctedFixture: &correctedFixture{correctionFixture: &other}, clock: f.clock}
}

func (f *roundFixture) bundleDir(t *testing.T, record ledgerRecord) string {
	t.Helper()
	dir, err := agentBundlePath(f.l, record)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func chmodFor(t *testing.T, dir string, mode os.FileMode) func() {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func moveAside(t *testing.T, path string) func() {
	t.Helper()
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Rename(path+".moved", path); err != nil {
			t.Fatal(err)
		}
	}
}

func copyOver(t *testing.T, from, to string) func() {
	t.Helper()
	original, err := os.ReadFile(to)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(to, data, 0600); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.WriteFile(to, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCorrectionRounds_SkipsUnreadableRechecks(t *testing.T) {
	f := newRoundFixture(t)
	other := f.otherEdition(t)
	c := f.firstRound(t)
	other.clock = f.clock
	_, otherReading := other.correct(t, other.source)
	otherCheck, otherDigest := other.recheck(t, otherReading, map[int]roundFinding{1: {"article_label", "section", "Section"}})
	f.clock = other.clock
	newerCheck, newerDigest := f.answerRecheckAs(t, f.exportRecheck(t, c.firstReading), "newer-model", map[int]roundFinding{1: {"article_label", "section", "Section"}})
	newerDir := f.bundleDir(t, newerCheck)
	restoreOther := chmodFor(t, f.bundleDir(t, otherCheck), 0755)
	defer restoreOther()
	restoreNewer := chmodFor(t, newerDir, 0755)
	second, _ := f.recoveredSecondRound(t, c)
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	prove := func() error {
		bound, err := proofCorrection(f.l, second, f.visionKey, ocr, terms)
		if err == nil && bound.depth != 2 {
			err = errors.New("unexpected depth")
		}
		return err
	}
	refused := func(name string, l *ledger, key string, vision bundleContents, digest string) {
		t.Helper()
		if _, err := resolveCorrectionBase(l, key, vision, digest, ocr, terms); err == nil || !strings.Contains(err.Error(), "source check not found") {
			t.Fatalf("%s: resolved an unreadable re-check: %v", name, err)
		}
	}
	if err := prove(); err != nil {
		t.Fatalf("unreadable re-checks blocked the proof: %v", err)
	}
	refused("other edition", f.l, other.visionKey, other.vision, otherDigest)
	refused("newer mode", f.l, f.visionKey, f.vision, newerDigest)
	restoreNewer()

	restoreManifest := moveAside(t, filepath.Join(newerDir, "manifest.json"))
	if err := prove(); err != nil {
		t.Fatalf("a re-check without a manifest blocked the proof: %v", err)
	}
	f.assertRecovered(t, second, func(id string) (string, error) {
		result, err := importCorrectionWithLedger(context.Background(), f.l, f.reg, f.code, f.version, id, failingOptions(t), f.tick)
		return result.Key, err
	})
	refused("newer manifest", f.l, f.visionKey, f.vision, newerDigest)
	restoreManifest()

	firstDir := f.bundleDir(t, c.firstCheck)
	restoreCopy := copyOver(t, filepath.Join(firstDir, "manifest.json"), filepath.Join(newerDir, "manifest.json"))
	if _, err := resolveCorrectionBase(f.l, f.visionKey, f.vision, c.firstDigest, ocr, terms); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("accepted a copied manifest beside the original: %v", err)
	}
	restoreFirst := chmodFor(t, firstDir, 0755)
	if _, err := f.exportRound(t, c.firstDigest); err == nil {
		t.Fatal("exported from a copied manifest")
	}
	if err := prove(); err == nil {
		t.Fatal("proved a correction through a copied manifest")
	}
	restoreFirst()
	restoreCopy()
	if err := prove(); err != nil {
		t.Fatalf("restored chain: %v", err)
	}
}

func TestCorrectionRounds_SkipsUnreadableCorrections(t *testing.T) {
	f := newRoundFixture(t)
	run, err := f.exportRound(t, f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}}))
	if err != nil {
		t.Fatal(err)
	}
	var c roundChain
	c.first, c.firstReading = f.commitRound(t, run)
	other, otherReading := f.correct(t, f.source)
	c.firstCheck, c.firstDigest = f.recheck(t, c.firstReading, firstRecheckFindings())
	otherDir := f.bundleDir(t, other)
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	prove := func(record ledgerRecord) error {
		_, e := proofCorrection(f.l, record, f.visionKey, ocr, terms)
		return e
	}
	recheckRefused := func(name string) {
		t.Helper()
		if _, _, e := exportCorrectedCheckLocked(context.Background(), f.l, f.reg, f.code, f.version, f.request(t, "corrected_check", otherReading), f.opts, f.tick()); e == nil || !strings.Contains(e.Error(), "corrected reading not found") {
			t.Fatalf("%s: exported a re-check of an unreadable correction: %v", name, e)
		}
	}

	restoreMode := chmodFor(t, otherDir, 0755)
	second, _ := f.recoveredSecondRound(t, c)
	if err = prove(second); err != nil {
		t.Fatalf("an unreadable sibling correction blocked the proof: %v", err)
	}
	recheckRefused("mode")
	restoreMode()

	restoreManifest := moveAside(t, filepath.Join(otherDir, "manifest.json"))
	if err = prove(second); err != nil {
		t.Fatalf("a sibling correction without a manifest blocked the proof: %v", err)
	}
	f.assertRecovered(t, second, func(id string) (string, error) {
		result, e := importCorrectionWithLedger(context.Background(), f.l, f.reg, f.code, f.version, id, failingOptions(t), f.tick)
		return result.Key, e
	})
	recheckRefused("manifest")
	restoreManifest()

	for _, record := range []ledgerRecord{c.first, other, second} {
		if err = prove(record); err != nil {
			t.Fatalf("restored proof of %s: %v", record.AgentRunID, err)
		}
	}
	f.exportRecheck(t, otherReading)
}

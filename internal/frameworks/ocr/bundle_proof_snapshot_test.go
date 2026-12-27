package ocr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVisionProof_DebitUsesVerifiedSnapshot(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("prepare: %v", err)
	}
	key := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	bundle, err := readVerifiedVisionBundle(l, key, reg.OCRProviderTerms)
	if err != nil {
		t.Fatal(err)
	}
	before, err := loadCheckPages(work, key, bundle)
	if err != nil {
		t.Fatal(err)
	}
	activation := activationFixture(t)
	activation.PageCount = int64(len(before))
	digest, err := writeOpenAIActivation(work, activation)
	if err != nil {
		t.Fatal(err)
	}
	checker := checkerKey{VisionManifest: hashLine(bundle.Manifest), Recipe: activation.RecipeSHA256, Terms: strings.Repeat("b", 64)}
	expected, err := makeOpenAIDebit(work, before, checker, digest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "vision", key, "pages.jsonl"), []byte("corrupt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := loadCheckPages(work, key, bundle)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := makeOpenAIDebit(work, pages, checker, digest)
	if err != nil || actual != expected {
		t.Fatalf("debit changed after disk mutation: %v", err)
	}
}

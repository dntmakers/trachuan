package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareVision_RetriesDamagedEvidenceAndBundle(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	cap.VisionRequests = 3
	reg.OCRCaps[0] = cap
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 3, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	path := onlyVisionBundle(t, work)
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("pages: %v %v", entries, err)
	}
	if err = os.Remove(filepath.Join(work, "ocr", "pages", entries[0].Name())); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "recipe.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(false); err == nil || *calls != 2 {
		t.Fatalf("unapproved: calls=%d err=%v", *calls, err)
	}
	changed := append([][]byte(nil), images...)
	changed[1] = images[0]
	if err = prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, changed, 3, 4640000, true, func() time.Time { return *now }, client); err == nil || *calls != 2 {
		t.Fatalf("changed render: calls=%d err=%v", *calls, err)
	}
	if err = run(true); err != nil || *calls != 3 {
		t.Fatalf("retry: calls=%d err=%v", *calls, err)
	}
	retired, err := os.ReadDir(filepath.Join(work, "ocr", "retired"))
	if err != nil || len(retired) != 1 {
		t.Fatalf("retired: %v %v", retired, err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if err = verifyVisionBundle(l, filepath.Base(path), reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	superseded := 0
	for _, r := range l.records {
		if r.Kind == "supersede" {
			superseded++
		}
	}
	if superseded != 1 {
		t.Fatalf("supersede=%d", superseded)
	}
}

func TestPrepareCheck_RetriesDamagedEvidenceAndBundle(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	cap.ClaudeUSD = "10.00"
	reg.OCRCaps[0] = cap
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 10000000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil || len(checks) != 1 {
		t.Fatalf("checks: %v %v", checks, err)
	}
	key := checks[0].Name()
	path := filepath.Join(work, "ocr", "check", key)
	calls, err := os.ReadDir(filepath.Join(work, "ocr", "calls"))
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls: %v %v", calls, err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "calls", calls[0].Name()), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "check.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	before := fake.vision + fake.preflight + fake.count + fake.checker
	if err = run(false); err == nil || fake.vision+fake.preflight+fake.count+fake.checker != before {
		t.Fatalf("unapproved: %+v %v", fake, err)
	}
	if err = run(true); err != nil || fake.checker != 2 {
		t.Fatalf("retry: %+v %v", fake, err)
	}
	retired, err := os.ReadDir(filepath.Join(work, "ocr", "retired"))
	if err != nil || len(retired) != 1 {
		t.Fatalf("retired: %v %v", retired, err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if _, err = proofCheck(l, filepath.Base(onlyVisionBundle(t, work)), key, reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	superseded := 0
	for _, r := range l.records {
		if r.Kind == "supersede" {
			superseded++
		}
	}
	if superseded != 1 {
		t.Fatalf("supersede=%d", superseded)
	}
}

func TestPrepare_RejectsStageProofBeforeRetirement(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	if err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client); err != nil {
		t.Fatal(err)
	}
	visionPath := onlyVisionBundle(t, work)
	visionKey := filepath.Base(visionPath)
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("checks: %v %v", entries, err)
	}
	checkKey := entries[0].Name()
	checkPath := filepath.Join(work, "ocr", "check", checkKey)
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	sequence, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, name := range []string{"manifest.json", "recipe.json", "pages.jsonl", "images/1.jpg", "images/2.jpg"} {
		files[name], err = os.ReadFile(filepath.Join(visionPath, name))
		if err != nil {
			t.Fatal(err)
		}
	}
	vision.Pages[0].Text = "changed"
	pages, digest, err := encodeBundlePages(vision.Pages)
	if err != nil {
		t.Fatal(err)
	}
	vision.Vision.Pages = fileReference{SHA256: digest, Size: int64(len(pages))}
	files["pages.jsonl"] = pages
	files["manifest.json"], _, err = encodeVisionManifest(vision.Vision)
	if err != nil {
		t.Fatal(err)
	}
	if err = publishVisionFiles(l, sequence, visionKey, files, reg.OCRProviderTerms, true); err == nil {
		t.Fatal("accepted invalid Vision stage proof")
	}
	if _, err = os.Stat(visionPath); err != nil {
		t.Fatal("retired Vision before stage proof")
	}
	check, err := readBundle(work, "check", checkKey)
	if err != nil {
		t.Fatal(err)
	}
	checkFiles := map[string][]byte{}
	for _, name := range []string{"manifest.json", "recipe.json", "check.json"} {
		checkFiles[name], err = os.ReadFile(filepath.Join(checkPath, name))
		if err != nil {
			t.Fatal(err)
		}
	}
	checkFiles["check.json"] = []byte(`{}`)
	check.Check.Evidence = fileReference{SHA256: hashLine(checkFiles["check.json"]), Size: int64(len(checkFiles["check.json"]))}
	checkFiles["manifest.json"], _, err = encodeCheckManifest(check.Check)
	if err != nil {
		t.Fatal(err)
	}
	if err = publishCheckFiles(l, sequence, visionKey, checkKey, checkFiles, reg.OCRProviderTerms, true); err == nil {
		t.Fatal("accepted invalid checker stage proof")
	}
	if _, err = os.Stat(checkPath); err != nil {
		t.Fatal("retired checker before stage proof")
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "retired")); !os.IsNotExist(err) {
		t.Fatalf("unexpected retirement: %v", err)
	}
}

func TestPrepareVision_RetriesAfterReplacementFailure(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	cap.VisionRequests = 4
	reg.OCRCaps[0] = cap
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 4, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	path := onlyVisionBundle(t, work)
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(work, "ocr", "pages", entries[0].Name())); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "recipe.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	original := client.http.Transport
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, readErr := io.Copy(io.Discard, r.Body); readErr != nil {
			return nil, readErr
		}
		*calls++
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
	})
	if err = run(true); err == nil || *calls != 3 {
		t.Fatalf("failed replacement: calls=%d error=%v", *calls, err)
	}
	client.http.Transport = original
	if err = run(true); err != nil || *calls != 4 {
		t.Fatalf("retry replacement: calls=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_ExhaustedRetryPreservesEvidence(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	path := onlyVisionBundle(t, work)
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil {
		t.Fatal(err)
	}
	evidence := filepath.Join(work, "ocr", "pages", entries[0].Name())
	saved, err := os.ReadFile(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(evidence); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "recipe.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(work, "ocr", "ledger.jsonl")
	before, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if err = run(true); err == nil || *calls != 2 {
		t.Fatalf("cap: calls=%d err=%v", *calls, err)
	}
	after, err := os.ReadFile(ledger)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ledger changed: %v", err)
	}
	if err = os.WriteFile(evidence, saved, 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(false); err != nil || *calls != 2 {
		t.Fatalf("restore: calls=%d err=%v", *calls, err)
	}
}

func TestPrepareCheck_ExhaustedRetryPreservesEvidence(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadDir(filepath.Join(work, "ocr", "calls"))
	if err != nil {
		t.Fatal(err)
	}
	evidence := filepath.Join(work, "ocr", "calls", calls[0].Name())
	saved, err := os.ReadFile(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(evidence, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "check", checks[0].Name(), "check.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(work, "ocr", "ledger.jsonl")
	before, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if err = run(true); err == nil || fake.checker != 1 {
		t.Fatalf("cap: %+v err=%v", fake, err)
	}
	after, err := os.ReadFile(ledger)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ledger changed: %v", err)
	}
	if err = os.WriteFile(evidence, saved, 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(false); err != nil || fake.checker != 1 {
		t.Fatalf("restore: %+v err=%v", fake, err)
	}
}

func TestPrepareCheck_SymlinkedDamagedBundleSendsNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	cap.ClaudeUSD = "10.00"
	reg.OCRCaps[0] = cap
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 10000000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadDir(filepath.Join(work, "ocr", "calls"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "calls", calls[0].Name()), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "ocr", "check", checks[0].Name())
	moved := filepath.Join(work, "elsewhere")
	if err = os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(moved, path); err != nil {
		t.Fatal(err)
	}
	before := fake.vision + fake.preflight + fake.count + fake.checker
	err = run(true)
	if err == nil || fake.vision+fake.preflight+fake.count+fake.checker != before {
		t.Fatalf("symlink: %+v err=%v", fake, err)
	}
}

func TestPrepareVision_SymlinkedDamagedBundleSendsNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	cap.VisionRequests = 3
	reg.OCRCaps[0] = cap
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 3, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	path := onlyVisionBundle(t, work)
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(work, "ocr", "pages", entries[0].Name())); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(work, "elsewhere")
	if err = os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(moved, path); err != nil {
		t.Fatal(err)
	}
	if err = run(true); err == nil || *calls != 2 {
		t.Fatalf("symlink: calls=%d err=%v", *calls, err)
	}
}

func TestPrepareVision_InsufficientLedgerCapacityPreservesEvidence(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	cap.VisionRequests = 3
	reg.OCRCaps[0] = cap
	images := prepareVisionImages(t)
	if err := prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 3, 4640000, false, func() time.Time { return *now }, client); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "ocr", "pages", entries[0].Name())
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.registry = reg
	vision := onlyVisionBundle(t, work)
	key := filepath.Base(vision)
	term, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
	if err != nil {
		t.Fatal(err)
	}
	var before []byte
	provider := func(ctx context.Context, _ []byte) (string, error) {
		if e := recordSend(ctx, "oauth", "", "", *now, true); e != nil {
			return "", e
		}
		stat, e := l.file.Stat()
		if e != nil {
			return "", e
		}
		l.sizeLimit = stat.Size() + 1024
		before, e = os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
		if e != nil {
			return "", e
		}
		return "", testPaidSend(ctx, "vision", googleTermsID, hashLine(term), *now)
	}
	if _, err = runVision(context.Background(), l, cap, 3, googleTermsID, hashLine(term), key, images, func() time.Time { return *now }, provider, true); err == nil {
		t.Fatal("accepted insufficient ledger capacity")
	}
	after, err := os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ledger changed: %v", err)
	}
	if err = os.WriteFile(path, saved, 0600); err != nil {
		t.Fatal(err)
	}
	l.sizeLimit = 0
	if _, err = runVision(context.Background(), l, cap, 3, googleTermsID, hashLine(term), key, images, func() time.Time { return *now }, nil); err != nil || *calls != 2 {
		t.Fatalf("restore: calls=%d err=%v", *calls, err)
	}
}

func TestPrepareVision_SymlinkedRetiredSendsNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	cap.VisionRequests = 3
	reg.OCRCaps[0] = cap
	run := func(retry bool) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 3, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(work, "ocr", "pages", entries[0].Name())); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(onlyVisionBundle(t, work), "recipe.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(work, "ocr", "ledger.jsonl")
	before, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	prior := *calls
	pages := &symlinkVisionPages{memoryVisionPages: memoryVisionPages(prepareVisionImages(t)), path: filepath.Join(work, "ocr", "retired"), target: t.TempDir()}
	err = prepareVisionSource(context.Background(), managed, work, reg, cap, googleTermsID, pages, 3, 4640000, true, func() time.Time { return *now }, client)
	after, readErr := os.ReadFile(ledger)
	if err == nil || *calls != prior || readErr != nil || !bytes.Equal(before, after) {
		t.Fatalf("retry: calls=%d prior=%d error=%v ledger error=%v unchanged=%v", *calls, prior, err, readErr, bytes.Equal(before, after))
	}
}

func TestPrepareCheck_SymlinkedRetiredSendsNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	cap.ClaudeUSD = "10.00"
	reg.OCRCaps[0] = cap
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 10000000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadDir(filepath.Join(work, "ocr", "calls"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "calls", calls[0].Name()), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "check", checks[0].Name(), "check.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(work, "ocr", "ledger.jsonl")
	before, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.registry = reg
	if err = os.Symlink(t.TempDir(), filepath.Join(work, "ocr", "retired")); err != nil {
		t.Fatal(err)
	}
	prior := fake.vision + fake.preflight + fake.count + fake.checker
	err = prepareCheck(context.Background(), l, filepath.Base(onlyVisionBundle(t, work)), reg, cap, 2, 10000000, true, func() time.Time { return *now }, client)
	after, readErr := os.ReadFile(ledger)
	if err == nil || fake.vision+fake.preflight+fake.count+fake.checker != prior || readErr != nil || !bytes.Equal(before, after) {
		t.Fatalf("retry: calls=%+v prior=%d error=%v ledger error=%v unchanged=%v", fake, prior, err, readErr, bytes.Equal(before, after))
	}
}

type symlinkVisionPages struct {
	memoryVisionPages
	path, target string
}

func (p *symlinkVisionPages) reference(i int) (fileReference, error) {
	if err := os.Symlink(p.target, p.path); err != nil && !os.IsExist(err) {
		return fileReference{}, err
	}
	return p.memoryVisionPages.reference(i)
}

func TestOpenRetirableBundle_RejectsSymlinkedRetired(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	if err := prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client); err != nil {
		t.Fatal(err)
	}
	key := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	sequence, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(t.TempDir(), filepath.Join(work, "ocr", "retired")); err != nil {
		t.Fatal(err)
	}
	source, bundle, target, err := sequence.openRetirableBundle("vision", key)
	if err == nil {
		_ = source.Close()
		_ = bundle.Close()
		_ = target.Close()
		t.Fatal("accepted symlinked retirement target")
	}
}

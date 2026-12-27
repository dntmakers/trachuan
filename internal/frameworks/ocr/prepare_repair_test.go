package ocr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
	"golang.org/x/sys/unix"
)

func TestPrepareVision_RepairsCorruptMemberWithoutDebit(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	run := func() error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	path := onlyVisionBundle(t, work)
	if err := os.WriteFile(filepath.Join(path, "pages.jsonl"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "images", "1.jpg"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Fatalf("unexpected sends: %d", *calls)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	debits := 0
	for _, record := range l.records {
		if record.Kind == "vision" {
			debits++
		}
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if debits != 2 {
		t.Fatalf("unexpected debits: %d", debits)
	}
	retired, err := os.ReadDir(filepath.Join(work, "ocr", "retired"))
	if err != nil || len(retired) != 1 {
		t.Fatalf("retired=%v error=%v", retired, err)
	}
	if err := run(); err != nil || *calls != 2 {
		t.Fatalf("reuse error=%v calls=%d", err, *calls)
	}
}

func TestPrepareVision_RejectsDifferentRenderWithoutRetirement(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	run := func(pages [][]byte) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, pages, 2, 4640000, false, func() time.Time { return *now }, client)
	}
	if err := run(images); err != nil {
		t.Fatal(err)
	}
	original := onlyVisionBundle(t, work)
	changed := append([][]byte(nil), images...)
	changed[0] = images[1]
	if err := run(changed); err == nil {
		t.Fatal("accepted changed render")
	}
	if *calls != 2 {
		t.Fatal("changed render caused send")
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("original bundle retired: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "ocr", "retired")); !os.IsNotExist(err) {
		t.Fatalf("unexpected retirement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(original, "recipe.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(changed); err == nil || *calls != 2 {
		t.Fatalf("corrupt bundle with changed render: sends=%d error=%v", *calls, err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("corrupt bundle retired despite changed render: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "ocr", "retired")); !os.IsNotExist(err) {
		t.Fatalf("unexpected retirement: %v", err)
	}
}

func TestPrepareVision_BrokenPaidEvidenceRetiresNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	run := func() error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	original := onlyVisionBundle(t, work)
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "pages"))
	if err != nil || len(entries) < 1 {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(work, "ocr", "pages", entries[0].Name())); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(original, "recipe.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(); err == nil {
		t.Fatal("accepted damaged paid evidence")
	}
	if *calls != 2 {
		t.Fatal("damaged evidence caused send")
	}
	if _, err = os.Stat(original); err != nil {
		t.Fatal("retired bundle with damaged evidence")
	}
}

func TestPrepareVision_ConcurrentOneDebit(t *testing.T) {
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	cap.VisionRequests = 1
	reg.OCRCaps[0] = cap
	images := prepareVisionImages(t)[:1]
	entered, release := make(chan struct{}), make(chan struct{})
	blocked := make(chan struct{})
	var once sync.Once
	originalFlock := flockLedger
	flockLedger = func(fd, flags int) error {
		err := originalFlock(fd, flags)
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			once.Do(func() { close(blocked) })
		}
		return err
	}
	defer func() { flockLedger = originalFlock }()
	ctx := testwait.Context(t, context.Background())
	var calls atomic.Int32
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return nil, err
		}
		if calls.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Request: r}, nil
	})
	done := make(chan error, 2)
	run := func() {
		done <- prepareVisionForTest(ctx, managed, work, reg, cap, googleTermsID, images, 1, 4640000, false, func() time.Time { return *now }, client)
	}
	go run()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go run()
	select {
	case <-blocked:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(release)
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("sends=%d", calls.Load())
	}
	l, err := openLedgerWithContext(ctx, managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	debits := 0
	for _, record := range l.records {
		if record.Kind == "vision" {
			debits++
		}
	}
	if debits != 1 {
		t.Fatalf("vision debits=%d", debits)
	}
}

func onlyVisionBundle(t *testing.T, work string) string {
	t.Helper()
	parent := filepath.Join(work, "ocr", "vision")
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 {
		t.Fatalf("vision entries=%v error=%v", entries, err)
	}
	return filepath.Join(parent, entries[0].Name())
}

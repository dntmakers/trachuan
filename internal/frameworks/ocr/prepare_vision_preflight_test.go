package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type invalidVisionPages struct{ memoryVisionPages }

func (p invalidVisionPages) reference(i int) (fileReference, error) {
	if i == 1 {
		return fileReference{}, errors.New("invalid rendered page")
	}
	return p.memoryVisionPages.reference(i)
}

type cancelVisionPages struct {
	memoryVisionPages
	cancel     context.CancelFunc
	cancelRef  int
	cancelRead int
	refs       []int
	reads      []int
}

func (p *cancelVisionPages) reference(i int) (fileReference, error) {
	p.refs = append(p.refs, i)
	if i == p.cancelRef {
		p.cancel()
	}
	return p.memoryVisionPages.reference(i)
}

func (p *cancelVisionPages) read(i int) ([]byte, func(), error) {
	p.reads = append(p.reads, i)
	if i == p.cancelRead {
		p.cancel()
	}
	return p.memoryVisionPages.read(i)
}

func TestPrepareVision_CancellationStopsPageSweep(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		ref, read, wantRefs, wantReads int
	}{
		{"reference", 0, -1, 1, 0},
		{"first page", -1, 0, 1, 1},
		{"last page", -1, 1, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
			ledgerPath := filepath.Join(work, "ocr", "ledger.jsonl")
			before, err := os.ReadFile(ledgerPath)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(filepath.Join(managed, "work-root.json")); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pages := &cancelVisionPages{memoryVisionPages: memoryVisionPages(prepareVisionImages(t)), cancel: cancel, cancelRef: tc.ref, cancelRead: tc.read}
			err = prepareVisionSource(ctx, managed, work, reg, cap, googleTermsID, pages, 2, 4640000, false, func() time.Time { return *now }, client)
			if !errors.Is(err, context.Canceled) || len(pages.refs) != tc.wantRefs || len(pages.reads) != tc.wantReads || *calls != 0 {
				t.Fatalf("refs=%v reads=%v sends=%d error=%v", pages.refs, pages.reads, *calls, err)
			}
			after, err := os.ReadFile(ledgerPath)
			if err != nil || string(before) != string(after) {
				t.Fatalf("ledger changed: %v", err)
			}
		})
	}
}

func TestPrepareVision_RejectsInvalidLaterPageBeforeSend(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	pages := invalidVisionPages{memoryVisionPages(prepareVisionImages(t))}
	err := prepareVisionSource(context.Background(), managed, work, reg, cap, googleTermsID, pages, 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || *calls != 0 {
		t.Fatalf("invalid page: sends=%d error=%v", *calls, err)
	}
}

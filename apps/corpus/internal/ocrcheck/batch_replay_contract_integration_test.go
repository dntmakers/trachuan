//go:build integration

package ocrcheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

const journalSubmission = "e0e0e0e0e0e0e0e0e0e0e0e0e0e0e0e0"

type responseFake struct {
	*FakeClient
	mu         sync.Mutex
	account    string
	owner      string
	creates    int
	gets       int
	lists      int
	loads      []string
	create     batchapi.RawResponse
	status     string
	perBatch   map[string][]BatchResult
	listErr    error
	resultSize int64
	onCreate   func()
	onGet      func()
}

func (c *responseFake) ListBatchesBounded(_ context.Context, after, before time.Time, _ int) ([]Batch, error) {
	c.lists++
	if c.listErr != nil || c.account != c.owner {
		return nil, c.listErr
	}
	var listed []Batch
	for _, b := range c.Batches {
		if !b.CreatedAt.Before(after) && !b.CreatedAt.After(before) {
			listed = append(listed, b)
		}
	}
	return listed, nil
}

func (c *responseFake) BatchResultIDs(_ context.Context, id string, maxBytes int64) ([]string, int64, error) {
	c.loads = append(c.loads, id)
	results, ok := c.perBatch[id]
	if !ok {
		results = c.Results
	}
	if c.resultSize > maxBytes {
		return nil, 0, errResultsBound
	}
	ids := make([]string, len(results))
	for i, r := range results {
		ids[i] = r.CustomID
	}
	return ids, c.resultSize, nil
}

func (c *responseFake) AccountFingerprint() string { return c.account }

func (c *responseFake) CreateResponse(context.Context, []Request) (batchapi.RawResponse, error) {
	c.mu.Lock()
	c.creates++
	hook := c.onCreate
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return c.create, nil
}

func (c *responseFake) GetResponse(_ context.Context, id string) (batchapi.RawResponse, error) {
	c.mu.Lock()
	c.gets++
	hook := c.onGet
	status := c.status
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return batchapi.RawResponse{Status: 200, Body: []byte(snapshotBody(id, status)), RequestID: "req_get", ReadComplete: true, ReadErrorClass: batchapi.ReadNone}, nil
}

type gatedRun struct {
	replayFixture
	g       *Database
	inv     *batchapi.Invocation
	docs    []Document
	client  *responseFake
	r       *Runner
	clients int
}

func newGatedRun(t *testing.T, members int) *gatedRun {
	t.Helper()
	ctx := context.Background()
	f := &gatedRun{replayFixture: newReplayFixture(t, 0)}
	dir := t.TempDir()
	for i := range members {
		pdf := []byte(fmt.Sprintf("synthetic PDF %d", i))
		digest := sha256.Sum256(pdf)
		hash := hex.EncodeToString(digest[:])
		path := filepath.Join(dir, hash)
		if err := os.WriteFile(path, pdf, 0600); err != nil {
			t.Fatal(err)
		}
		text := []byte(fmt.Sprintf("public OCR text %d", i))
		if _, err := ocrstore.Open(f.roots.OCR, f.pool).Put(ctx, hash, "vision-ocr/builtin-latest", "banhmi", pgtype.Int4{}, text); err != nil {
			t.Fatal(err)
		}
		entry, err := store.New(f.pool).GetOCRText(ctx, store.GetOCRTextParams{PdfSha256: hash, EngineID: "vision-ocr/builtin-latest"})
		if err != nil {
			t.Fatal(err)
		}
		f.texts = append(f.texts, entry)
		f.docs = append(f.docs, Document{Entry: entry, PDFPath: path, Text: text})
	}
	recordDirectGate(t, f.pool)
	for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
		if err := batchapi.PublishStoreMarker(root, 101, replayPrivateFile); err != nil {
			t.Fatal(err)
		}
	}
	f.inv = f.invocation(t)
	if !f.inv.Version2() {
		t.Fatal("the gated invocation selected the old format")
	}
	f.g = NewGuardedDatabase(f.pool, f.roots.OCR, f.inv)
	f.client = &responseFake{FakeClient: &FakeClient{Tokens: 100}, account: replayAccount, owner: replayAccount, status: "in_progress"}
	f.r = &Runner{Repository: f.g, Contract: f.inv, Renderer: &fakeRenderer{pages: fakePages(t, 1)}, CountPages: func(context.Context, []byte) (int, error) { return 1, nil }, Now: time.Now, LoadDocuments: func(context.Context) ([]Document, error) { return f.docs, nil }}
	f.r.NewClient = func() (Client, error) {
		f.clients++
		return f.client, nil
	}
	return f
}

func (f *gatedRun) options() Options {
	o := options()
	o.Batch = true
	return o
}

func (f *gatedRun) submitted(t *testing.T) []Attempt {
	t.Helper()
	ctx := context.Background()
	attempts, err := f.g.BeginBatch(ctx, replayIntents(f.texts), options().CheckerID(), journalSubmission, replayAccount, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	call, err := f.g.AllocateCreateCall(ctx, f.inv, journalSubmission)
	if err != nil {
		t.Fatal(err)
	}
	published := f.publishCreate(t, call, 200, createReceiptBody)
	if outcome, applyErr := f.g.ApplyCreateCapture(ctx, f.inv, published, time.Now()); applyErr != nil || outcome.Disposition != "applied" {
		t.Fatalf("create %+v error %v", outcome, applyErr)
	}
	return attempts
}

func (f *gatedRun) publishCreate(t *testing.T, call string, status int, body string) batchapi.ResponseCapture {
	t.Helper()
	catalog, err := f.g.SubmissionCatalog(context.Background(), journalSubmission)
	if err != nil {
		t.Fatal(err)
	}
	c := batchapi.CaptureFromResponse(journalSubmission, call, "create", replayAccount, batchapi.RawResponse{Status: status, Body: []byte(body), RequestID: "req_create", ReadComplete: true, ReadErrorClass: batchapi.ReadNone})
	for _, id := range catalog.CustomIDs {
		c.Requests = append(c.Requests, batchapi.CapturedRequest{CustomID: id})
	}
	published, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures)
	if err != nil {
		t.Fatal(err)
	}
	return published
}

func (f *gatedRun) publishGet(t *testing.T, status string) (string, int64) {
	t.Helper()
	id, sequence, err := f.g.AllocateGetCall(context.Background(), f.inv, journalSubmission)
	if err != nil {
		t.Fatal(err)
	}
	c := batchapi.CaptureFromResponse(journalSubmission, id, "get", replayAccount, batchapi.RawResponse{Status: 200, Body: []byte(snapshotBody("batch_synthetic", status)), RequestID: "req_get", ReadComplete: true, ReadErrorClass: batchapi.ReadNone})
	c.ProviderJobID, c.GetSequence = "batch_synthetic", sequence
	if _, err = batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
		t.Fatal(err)
	}
	return id, sequence
}

func (f *gatedRun) calls(t *testing.T) []BatchCall {
	t.Helper()
	calls, err := f.g.BatchCalls(context.Background(), journalSubmission)
	if err != nil {
		t.Fatal(err)
	}
	return calls
}

func TestJournalReplay_RestartAppliesASavedGetBeforeTheNextSequenceOrClient(t *testing.T) {
	f := newGatedRun(t, 2)
	f.submitted(t)
	saved, _ := f.publishGet(t, "in_progress")
	f.r.NewClient = func() (Client, error) {
		f.clients++
		calls := f.calls(t)
		if len(calls) != 2 || calls[1].CaptureID != saved || calls[1].Disposition != "applied" {
			return nil, fmt.Errorf("client built before the saved Get was applied: %+v", calls)
		}
		return f.client, nil
	}
	if _, err := f.r.Run(context.Background(), nil, f.options()); err != nil {
		t.Fatal(err)
	}
	calls := f.calls(t)
	if f.clients != 1 || f.client.gets != 1 || f.client.creates != 0 || len(calls) != 3 {
		t.Fatalf("clients %d gets %d creates %d calls %+v", f.clients, f.client.gets, f.client.creates, calls)
	}
	if calls[1].CaptureID != saved || calls[1].Disposition != "applied" || calls[1].GetSequence != 1 || calls[2].GetSequence != 2 || calls[2].Disposition != "applied" {
		t.Fatalf("calls %+v", calls)
	}
	r, _, err := f.g.BatchReplay(context.Background(), journalSubmission)
	if err != nil || r.LastProcessedGet != 2 || r.LastAppliedGet != 2 {
		t.Fatalf("replay %+v error %v", r, err)
	}
}

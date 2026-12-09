package classify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

type contractStub struct{ version2 bool }

func (c contractStub) Version2() bool { return c.version2 }

type responseFixture struct {
	*fakeClient
	createRaw *batchapi.RawResponse
}

func (f *responseFixture) CreateResponse(ctx context.Context, requests []batchapi.Request) (batchapi.RawResponse, error) {
	if f.createRaw != nil {
		f.creates++
		return *f.createRaw, nil
	}
	raw, status, err := f.CreateRaw(ctx, requests)
	return batchapi.RawResponse{Status: status, Body: raw, RequestID: "req_create", ReadComplete: err == nil, ReadErrorClass: readClass(err)}, err
}

func (f *responseFixture) GetResponse(ctx context.Context, id string) (batchapi.RawResponse, error) {
	raw, status, err := f.GetRaw(ctx, id)
	return batchapi.RawResponse{Status: status, Body: raw, RequestID: "req_get", ReadComplete: err == nil, ReadErrorClass: readClass(err)}, err
}

func readClass(err error) string {
	if err != nil {
		return batchapi.ReadTransportError
	}
	return batchapi.ReadNone
}

func responseFiles(t *testing.T, r *Runner, id string) (string, []os.DirEntry) {
	t.Helper()
	dir := filepath.Join(r.IntentDir, "evidence", id, "responses")
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, files
}

func TestProviderCreate_Version2CaptureOnlyWithAGate(t *testing.T) {
	ctx := context.Background()
	r, ledger, client, o := screenFixture(t)
	r.Contract = contractStub{version2: true}
	r.Client = &responseFixture{fakeClient: client}
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	s := ledger.rows[0]
	dir, files := responseFiles(t, r, s.ID)
	operations := map[string]batchapi.ResponseCapture{}
	for _, file := range files {
		c, err := batchapi.ReadResponseCapture(dir, file.Name(), batchapi.ClassificationCaptures)
		if err != nil {
			t.Fatal(err)
		}
		operations[c.Operation] = c
	}
	create, get := operations["create"], operations["get"]
	if create.Historical || !create.ReadComplete || create.Status != 200 || create.RequestID != "req_create" || create.AccountFingerprint != s.AccountFingerprint || len(create.Requests) != 1 || create.Requests[0].CustomID != customID(s.ID, 0) || create.Requests[0].RequestHash != s.Items[0].RequestHash {
		t.Fatalf("create capture %+v", create)
	}
	if get.Historical || !get.ReadComplete || get.ProviderJobID != s.BatchID || get.GetSequence != 0 || get.RequestID != "req_get" {
		t.Fatalf("get capture %+v", get)
	}
	if s.State != "completed" || s.BatchID != "batch_synthetic" {
		t.Fatalf("submission %+v", s)
	}
}

func TestProviderCreate_OldFormatWithoutAGateKeepsExactBytes(t *testing.T) {
	ctx := context.Background()
	for _, contract := range []Contract{nil, contractStub{}} {
		r, ledger, client, o := screenFixture(t)
		r.Contract = contract
		r.Client = &responseFixture{fakeClient: client}
		if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
			t.Fatal(err)
		}
		s := ledger.rows[0]
		dir, files := responseFiles(t, r, s.ID)
		for _, file := range files {
			data, err := os.ReadFile(filepath.Join(dir, file.Name()))
			if err != nil {
				t.Fatal(err)
			}
			var saved providerResponse
			if err = json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(saved)
			if err != nil || string(want) != string(data) || strings.Contains(string(data), "format_version") || saved.ID+".json" != file.Name() {
				t.Fatalf("old capture %s differs: %s", file.Name(), data)
			}
		}
	}
}

func TestProviderCreate_Version2RecordsMissingAndOversizedResponses(t *testing.T) {
	ctx := context.Background()
	for name, raw := range map[string]batchapi.RawResponse{
		"no response": {ReadErrorClass: batchapi.ReadTransportError},
		"too large":   {Status: 200, Body: []byte{}, ReadErrorClass: batchapi.ReadError, BodyTooLarge: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, ledger, client, o := screenFixture(t)
			client.beforeCreate = nil
			r.Contract = contractStub{version2: true}
			r.Client = &responseFixture{fakeClient: client, createRaw: &raw}
			if _, err := r.Screen(ctx, o, documents(), families()); err == nil {
				t.Fatal("a Create without a usable response was accepted")
			}
			s := ledger.rows[0]
			if s.BatchID != "" || s.ReserveMicroUSD == 0 {
				t.Fatalf("submission %+v", s)
			}
			if name == "too large" {
				files, err := os.ReadDir(filepath.Join(r.IntentDir, "evidence", s.ID, "responses"))
				if len(files) != 0 || (err != nil && !errors.Is(err, os.ErrNotExist)) {
					t.Fatalf("oversized response published %d files: %v", len(files), err)
				}
				return
			}
			dir, files := responseFiles(t, r, s.ID)
			if len(files) != 1 {
				t.Fatalf("files %d", len(files))
			}
			c, err := batchapi.ReadResponseCapture(dir, files[0].Name(), batchapi.ClassificationCaptures)
			if err != nil || c.Status != 0 || c.ReadComplete || c.ReadErrorClass != batchapi.ReadTransportError {
				t.Fatalf("capture %+v error %v", c, err)
			}
		})
	}
}

func TestReadStore_Version2EvidenceNeedsAGate(t *testing.T) {
	ctx := context.Background()
	r, ledger, client, o := screenFixture(t)
	r.Contract = contractStub{version2: true}
	r.Client = &responseFixture{fakeClient: client}
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	r.Contract = contractStub{}
	_, err := r.readStore()
	var contract *batchapi.ContractError
	if !errors.As(err, &contract) || contract.Code != batchapi.CodeGateMissing {
		t.Fatalf("version-2 evidence read without a gate: %v", err)
	}
	r.Contract = contractStub{version2: true}
	if _, err = r.readStore(); err != nil {
		t.Fatalf("gated store refused: %v", err)
	}
	if len(ledger.rows) != 1 {
		t.Fatalf("rows %d", len(ledger.rows))
	}
}

func TestReadStore_AdmitsTheStoreMarker(t *testing.T) {
	ctx := context.Background()
	r, _, _, o := screenFixture(t)
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.IntentDir, batchapi.StoreMarkerName), []byte("marker"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.readStore(); err != nil {
		t.Fatalf("store marker refused: %v", err)
	}
	if err := os.Mkdir(filepath.Join(r.IntentDir, "unknown"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.readStore(); err == nil {
		t.Fatal("unknown store entry admitted")
	}
}

func historicalCaptures(owner string, responses ...providerResponse) []batchapi.ResponseCapture {
	captures := make([]batchapi.ResponseCapture, len(responses))
	for i, v := range responses {
		if v.Owner == "" {
			v.Owner = owner
		}
		var requests []batchapi.CapturedRequest
		for _, ref := range v.Requests {
			requests = append(requests, batchapi.CapturedRequest{CustomID: ref.CustomID, RequestHash: ref.RequestHash})
		}
		captures[i] = batchapi.ResponseCapture{Historical: true, IntentID: v.Owner, CaptureID: v.ID, Operation: v.Operation, AccountFingerprint: v.AccountFingerprint, Status: v.Status, Body: v.Body, Requests: requests, ProviderJobID: v.BatchID}
	}
	return captures
}

type guardRecorder struct {
	calls []bool
	err   error
}

func (g *guardRecorder) CheckProviderCall(_ context.Context, tokenCount bool) error {
	g.calls = append(g.calls, tokenCount)
	if tokenCount {
		return nil
	}
	return g.err
}

func TestGuardedClient_ChecksTheLockBeforeEveryCall(t *testing.T) {
	ctx := context.Background()
	lost := &batchapi.ContractError{Code: batchapi.CodeLockLost}
	guard := &guardRecorder{err: lost}
	client := GuardedClient{Guard: guard}
	if client.AccountFingerprint() != "" {
		t.Fatal("unconfigured client reported an account")
	}
	calls := map[string]func() error{
		"create":          func() error { _, err := client.Create(ctx, nil); return err },
		"get":             func() error { _, err := client.Get(ctx, "batch_synthetic"); return err },
		"create raw":      func() error { _, _, err := client.CreateRaw(ctx, nil); return err },
		"get raw":         func() error { _, _, err := client.GetRaw(ctx, "batch_synthetic"); return err },
		"create response": func() error { _, err := client.CreateResponse(ctx, nil); return err },
		"get response":    func() error { _, err := client.GetResponse(ctx, "batch_synthetic"); return err },
		"results":         func() error { return client.StreamResults(ctx, "batch_synthetic", nil) },
		"pages":           func() error { return client.StreamPages(ctx, nil) },
		"cancel":          func() error { return client.Cancel(ctx, "batch_synthetic") },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, lost) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(guard.calls) != len(calls) {
		t.Fatalf("guard checked %d of %d calls", len(guard.calls), len(calls))
	}
	for _, tokenCount := range guard.calls {
		if tokenCount {
			t.Fatal("a batch call was checked as a token count")
		}
	}
}

func TestProviderError_KeepsInvocationRefusals(t *testing.T) {
	for _, code := range []string{batchapi.CodeLockLost, batchapi.CodeReadOnly} {
		err := fmt.Errorf("wrapped: %w", &batchapi.ContractError{Code: code})
		if got := providerError(err); got != err {
			t.Fatalf("%s rewritten as %v", code, got)
		}
	}
	if got := providerError(&batchapi.ContractError{Code: batchapi.CodeGateChanged}); strings.Contains(got.Error(), "gate_changed") {
		t.Fatalf("other contract refusal passed through: %v", got)
	}
}

func TestVerifyReceipt_HistoricalCreateStillAttachesWithoutSavedReceipt(t *testing.T) {
	ctx := context.Background()
	r, ledger, client, o := screenFixture(t)
	r.Client = &responseFixture{fakeClient: client}
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	s := ledger.rows[0]
	if err := os.Remove(filepath.Join(r.IntentDir, "submissions", s.ID+".batch")); err != nil {
		t.Fatal(err)
	}
	store, err := r.readStore()
	if err != nil {
		t.Fatal(err)
	}
	if receipt, ok := store.receipts[s.ID]; !ok || receipt.ID != s.BatchID || !store.successfulCreate[s.ID] {
		t.Fatalf("historical receipt %+v found %v", receipt, ok)
	}
}

func TestVerifyReceipt_Version2NeedsCompleteMatchingEvidence(t *testing.T) {
	ctx := context.Background()
	r, ledger, client, o := screenFixture(t)
	r.Contract = contractStub{version2: true}
	r.Client = &responseFixture{fakeClient: client}
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	s := ledger.rows[0]
	captures, err := readProviderResponses(filepath.Join(r.IntentDir, "evidence", s.ID, "responses"), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var create batchapi.ResponseCapture
	for _, c := range captures {
		if c.Operation == "create" {
			create = c
		}
	}
	if receipt, found, _, _, verifyErr := verifyReceipt(s, nil, []batchapi.ResponseCapture{create}); verifyErr != nil || !found || receipt.ID != s.BatchID {
		t.Fatalf("receipt %+v found %v error %v", receipt, found, verifyErr)
	}
	partial := create
	partial.ReadComplete, partial.ReadErrorClass = false, batchapi.ReadError
	if _, found, _, successful, verifyErr := verifyReceipt(s, nil, []batchapi.ResponseCapture{partial}); verifyErr != nil || found || !successful {
		t.Fatalf("partial capture found %v successful %v error %v", found, successful, verifyErr)
	}
	changed := create
	changed.Requests = []batchapi.CapturedRequest{{CustomID: create.Requests[0].CustomID, RequestHash: strings.Repeat("f", 64)}}
	if _, _, _, _, verifyErr := verifyReceipt(s, nil, []batchapi.ResponseCapture{changed}); verifyErr == nil {
		t.Fatal("a capture with another request hash verified")
	}
	if s.CostMicroUSD == 0 || !s.Settled || s.ReserveMicroUSD == 0 {
		t.Fatalf("charges %+v", s)
	}
}

func TestReadProviderResponses_ChecksTheEvidencePath(t *testing.T) {
	ctx := context.Background()
	for _, contract := range []Contract{nil, contractStub{version2: true}} {
		r, ledger, client, o := screenFixture(t)
		r.Contract = contract
		r.Client = &responseFixture{fakeClient: client}
		if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
			t.Fatal(err)
		}
		s := ledger.rows[0]
		dir := filepath.Join(r.IntentDir, "evidence", s.ID, "responses")
		if captures, err := readProviderResponses(dir, s.ID); err != nil || len(captures) != 2 {
			t.Fatalf("captures %d error %v", len(captures), err)
		}
		moved := filepath.Join(t.TempDir(), "responses")
		if err := os.Rename(dir, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := readProviderResponses(dir, s.ID); err == nil {
			t.Fatal("a symlinked responses directory was read")
		}
		if _, err := r.readStore(); err == nil {
			t.Fatal("the store read evidence through a symlink")
		}
	}
}

func TestProviderCreate_OversizedResponseBlocksAnotherCreateUntilReconciled(t *testing.T) {
	ctx := context.Background()
	r, ledger, client, o := screenFixture(t)
	client.beforeCreate = nil
	raw := batchapi.RawResponse{Status: 200, Body: []byte{}, ReadErrorClass: batchapi.ReadError, BodyTooLarge: true}
	r.Contract = contractStub{version2: true}
	r.Client = &responseFixture{fakeClient: client, createRaw: &raw}
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil {
		t.Fatal("an oversized Create was accepted")
	}
	creates := client.creates
	r.Now = func() time.Time { return ledger.rows[0].CreatedAt.Add(time.Hour) }
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil || !strings.Contains(err.Error(), "blocks new work") || client.creates != creates {
		t.Fatalf("second screen: creates %d error %v", client.creates, err)
	}
	if err := r.Reconcile(ctx, ledger.rows[0].ID, true); err == nil {
		t.Fatal("an oversized Create was abandoned inside the provider window")
	}
	if s := ledger.rows[0]; s.State != "uncertain" || s.BatchID != "" || s.ReserveMicroUSD == 0 {
		t.Fatalf("submission %+v", s)
	}
}

package batchapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	receiptIntentID = "0123456789abcdef0123456789abcdef"
	receiptAccount  = "fedcba9876543210fedcba9876543210"
)

func receiptCreatedAt() time.Time { return time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC) }

func receiptIntent() ReceiptIntent {
	return ReceiptIntent{IntentID: receiptIntentID, CustomIDs: []string{receiptIntentID + "-1", receiptIntentID + "-2"}, AccountFingerprint: receiptAccount, CreatedAt: receiptCreatedAt()}
}

func createCapture(captureID, body string) ResponseCapture {
	return ResponseCapture{IntentID: receiptIntentID, CaptureID: captureID, Operation: "create", AccountFingerprint: receiptAccount, Status: 200, Body: []byte(body), ReadComplete: true, ReadErrorClass: ReadNone, RequestID: "req_synthetic", Requests: []CapturedRequest{{CustomID: receiptIntentID + "-1"}, {CustomID: receiptIntentID + "-2"}}}
}

func publishedCapture(t *testing.T, root string, c ResponseCapture) ResponseCapture {
	t.Helper()
	published, err := PublishResponseCapture(root, "ocr-check-batch-responses", c, OCRCaptures)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ReadResponseCapture(root, filepath.Join("ocr-check-batch-responses", c.CaptureID+".json"), OCRCaptures)
	if err != nil {
		t.Fatal(err)
	}
	if read.SHA256 != published.SHA256 || read.Historical {
		t.Fatalf("published %+v read %+v", published, read)
	}
	return read
}

const receiptBody = `{"id":"batch_synthetic","type":"message_batch","processing_status":"in_progress","created_at":"2099-01-01T00:00:05.1234567Z","request_counts":{"processing":2}}`

func TestVerifyReceipt_CompleteRetainedEvidenceWithoutClient(t *testing.T) {
	root := t.TempDir()
	c := publishedCapture(t, root, createCapture("11111111111111111111111111111111", receiptBody))
	got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{c})
	want := time.Date(2099, 1, 1, 0, 0, 5, 123456000, time.UTC)
	if err != nil || !got.Found || got.Receipt.ID != "batch_synthetic" || !got.Receipt.CreatedAt.Equal(want) || got.Receipt.Status != "in_progress" || got.SeenID != "batch_synthetic" || !got.SuccessfulCreate {
		t.Fatalf("receipt %+v error %v", got, err)
	}
}

func TestVerifyReceipt_IncompleteVersion2CannotEstablishReceipt(t *testing.T) {
	root := t.TempDir()
	partial := createCapture("22222222222222222222222222222222", receiptBody)
	partial.ReadComplete, partial.ReadErrorClass = false, ReadError
	got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{publishedCapture(t, root, partial)})
	if err != nil || got.Found || !got.SuccessfulCreate || got.SeenID != "batch_synthetic" {
		t.Fatalf("receipt %+v error %v", got, err)
	}
	missing := strings.Replace(string(mustEnvelope(t, createCapture("33333333333333333333333333333333", receiptBody))), `"read_complete":true,`, "", 1)
	dir := filepath.Join(root, "ocr-check-batch-responses")
	if err = os.WriteFile(filepath.Join(dir, "33333333333333333333333333333333.json"), []byte(missing), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadResponseCapture(root, filepath.Join("ocr-check-batch-responses", "33333333333333333333333333333333.json"), OCRCaptures); err == nil {
		t.Fatal("capture without completeness was read")
	}
}

func TestVerifyReceipt_ConflictingCreateIdentitiesStop(t *testing.T) {
	root := t.TempDir()
	first := publishedCapture(t, root, createCapture("44444444444444444444444444444444", receiptBody))
	second := publishedCapture(t, root, createCapture("55555555555555555555555555555555", strings.Replace(receiptBody, "batch_synthetic", "batch_other", 1)))
	if got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{first, second}); err == nil {
		t.Fatalf("conflicting Create identities established %+v", got)
	}
	intent := receiptIntent()
	intent.Saved = &Receipt{ID: "batch_other", CreatedAt: receiptCreatedAt(), Status: "in_progress"}
	if got, err := VerifyReceipt(intent, []ResponseCapture{first}); err == nil {
		t.Fatalf("capture conflicting with saved receipt accepted %+v", got)
	}
	intent.Saved = &Receipt{ID: "batch_synthetic", CreatedAt: receiptCreatedAt(), Status: "in_progress"}
	if got, err := VerifyReceipt(intent, []ResponseCapture{first}); err != nil || !got.Found || got.Receipt != *intent.Saved {
		t.Fatalf("matching saved receipt %+v error %v", got, err)
	}
}

func TestVerifyReceipt_RejectsForeignOrChangedEvidence(t *testing.T) {
	for name, change := range map[string]func(*ResponseCapture, *ReceiptIntent){
		"reordered members": func(c *ResponseCapture, _ *ReceiptIntent) {
			c.Requests[0], c.Requests[1] = c.Requests[1], c.Requests[0]
		},
		"missing member": func(c *ResponseCapture, _ *ReceiptIntent) { c.Requests = c.Requests[:1] },
		"other account":  func(_ *ResponseCapture, i *ReceiptIntent) { i.AccountFingerprint = strings.Repeat("a", 32) },
		"other intent":   func(_ *ResponseCapture, i *ReceiptIntent) { i.IntentID = strings.Repeat("b", 32) },
		"request hashes": func(_ *ResponseCapture, i *ReceiptIntent) {
			i.RequestHashes = []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, intent := createCapture("66666666666666666666666666666666", receiptBody), receiptIntent()
			change(&c, &intent)
			if got, err := VerifyReceipt(intent, []ResponseCapture{c}); err == nil {
				t.Fatalf("receipt %+v", got)
			}
		})
	}
}

func TestVerifyReceipt_UnusableBodiesEstablishNothing(t *testing.T) {
	for name, body := range map[string]string{
		"before intent":    strings.Replace(receiptBody, "2099-01-01T00:00:05.1234567Z", "2098-12-31T23:58:59Z", 1),
		"no creation time": strings.Replace(receiptBody, `"created_at":"2099-01-01T00:00:05.1234567Z",`, "", 1),
		"unknown status":   strings.Replace(receiptBody, "in_progress", "paused", 1),
		"error envelope":   `{"type":"error","error":{"type":"api_error","message":"synthetic"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{createCapture("77777777777777777777777777777777", body)})
			if err != nil || got.Found || !got.SuccessfulCreate {
				t.Fatalf("receipt %+v error %v", got, err)
			}
		})
	}
	rejected := createCapture("88888888888888888888888888888888", `{"type":"error","error":{"type":"invalid_request_error","message":"synthetic"}}`)
	rejected.Status = 400
	if got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{rejected}); err != nil || got.Found || got.SuccessfulCreate {
		t.Fatalf("rejection %+v error %v", got, err)
	}
}

func TestVerifyReceipt_HistoricalCreateIsOnlyAHint(t *testing.T) {
	historical := ResponseCapture{Historical: true, IntentID: receiptIntentID, CaptureID: "99999999999999999999999999999999", Operation: "create", Status: 200, Body: []byte(receiptBody), Requests: []CapturedRequest{{CustomID: receiptIntentID + "-1"}, {CustomID: receiptIntentID + "-2"}}}
	got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{historical})
	if err != nil || got.Found || !got.SuccessfulCreate || got.SeenID != "batch_synthetic" {
		t.Fatalf("receipt %+v error %v", got, err)
	}
}

func TestRegisterBatchOwner_OneSubmissionPerBatch(t *testing.T) {
	owners := map[string]string{}
	for range 2 {
		if err := RegisterBatchOwner(owners, "batch_synthetic", "a"); err != nil {
			t.Fatalf("same owner refused: %v", err)
		}
	}
	if RegisterBatchOwner(owners, "batch_synthetic", "b") == nil {
		t.Fatal("second owner accepted")
	}
}

func TestVerifyReceipt_AmbiguousCreationTimeEstablishesNothing(t *testing.T) {
	first := createCapture("19191919191919191919191919191919", receiptBody)
	second := createCapture("20202020202020202020202020202020", strings.Replace(receiptBody, "00:00:05.1234567Z", "00:00:06Z", 1))
	got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{first, second, first})
	if err != nil || got.Found || got.SeenID != "batch_synthetic" || !got.SuccessfulCreate {
		t.Fatalf("receipt %+v error %v", got, err)
	}
	if got, err = VerifyReceipt(receiptIntent(), []ResponseCapture{first, first}); err != nil || !got.Found {
		t.Fatalf("identical rereads %+v error %v", got, err)
	}
}

func TestVerifyReceipt_InvalidSavedReceiptStops(t *testing.T) {
	for name, saved := range map[string]Receipt{
		"no identity":   {CreatedAt: receiptCreatedAt(), Status: "in_progress"},
		"no time":       {ID: "batch_synthetic", Status: "in_progress"},
		"before intent": {ID: "batch_synthetic", CreatedAt: receiptCreatedAt().Add(-2 * time.Minute)},
	} {
		t.Run(name, func(t *testing.T) {
			intent := receiptIntent()
			intent.Saved = &saved
			if got, err := VerifyReceipt(intent, nil); err == nil {
				t.Fatalf("receipt %+v", got)
			}
		})
	}
}

func TestVerifyReceipt_ContradictoryBodyIdentityStops(t *testing.T) {
	body := `{"id":"batch_synthetic","ID":"batch_other","type":"message_batch","processing_status":"in_progress"}`
	if _, _, err := ObservedBatchIdentity([]byte(body)); err == nil {
		t.Fatal("contradictory identities observed as one")
	}
	if got, err := VerifyReceipt(receiptIntent(), []ResponseCapture{createCapture("21212121212121212121212121212121", body)}); err == nil {
		t.Fatalf("receipt %+v", got)
	}
	for body, want := range map[string]string{
		`{"id":"batch_synthetic","processing_status":"ended"}`:       "batch_synthetic identified",
		`{"id":"batch_synthetic"}`:                                   "batch_synthetic weak",
		`{"id":"batch_synthetic","type":"error"}`:                    " weak",
		`{"id":"batch_synthetic","type":"message_batch","error":{}}`: " weak",
		`{"id":"batch_synthetic","type":"message"}`:                  " weak",
		`[]`:                      " weak",
		`{"id":"batch_synthetic"`: " weak",
		`{"Id":"batch_synthetic","processing_status":"in_progress"}`: " weak",
	} {
		id, identified, err := ObservedBatchIdentity([]byte(body))
		got := id + map[bool]string{true: " identified", false: " weak"}[identified]
		if err != nil || got != want {
			t.Fatalf("%s: got %q error %v, want %q", body, got, err, want)
		}
	}
}

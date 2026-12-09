package classify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

type providerBatch struct {
	ID        string
	CreatedAt time.Time
	Status    string
}
type rawBatchClient interface {
	CreateRaw(context.Context, []batchapi.Request) ([]byte, int, error)
	GetRaw(context.Context, string) ([]byte, int, error)
}
type rawResponseClient interface {
	CreateResponse(context.Context, []batchapi.Request) (batchapi.RawResponse, error)
	GetResponse(context.Context, string) (batchapi.RawResponse, error)
}
type providerRequestEvidence struct {
	CustomID    string `json:"custom_id"`
	RequestHash string `json:"request_hash"`
}
type providerResponse struct {
	Owner              string                    `json:"intent_id"`
	ID                 string                    `json:"capture_id"`
	Operation          string                    `json:"operation"`
	BatchID            string                    `json:"provider_job_id,omitempty"`
	AccountFingerprint string                    `json:"account_fingerprint"`
	Status             int                       `json:"http_status"`
	Requests           []providerRequestEvidence `json:"requests,omitempty"`
	Body               []byte                    `json:"body"`
}

func (r *Runner) version2() bool { return r.Contract != nil && r.Contract.Version2() }

func (r *Runner) captureBatchResponse(record providerResponse) (batchapi.ResponseCapture, error) {
	id, err := newID()
	if err != nil {
		return batchapi.ResponseCapture{}, err
	}
	record.ID = id
	if err = r.writeCapture(filepath.Join(r.IntentDir, "evidence", record.Owner, "responses", id+".json"), record); err != nil {
		return batchapi.ResponseCapture{}, err
	}
	requests := make([]batchapi.CapturedRequest, len(record.Requests))
	for i, v := range record.Requests {
		requests[i] = batchapi.CapturedRequest{CustomID: v.CustomID, RequestHash: v.RequestHash}
	}
	if record.Requests == nil {
		requests = nil
	}
	return batchapi.ResponseCapture{Historical: true, IntentID: record.Owner, CaptureID: id, Operation: record.Operation, AccountFingerprint: record.AccountFingerprint, Status: record.Status, Body: record.Body, Requests: requests, ProviderJobID: record.BatchID}, nil
}

func (r *Runner) publishResponse(c batchapi.ResponseCapture) (batchapi.ResponseCapture, error) {
	id, err := newID()
	if err != nil {
		return c, err
	}
	c.CaptureID = id
	var published batchapi.ResponseCapture
	err = r.withStoreLock(true, func() error {
		var publishErr error
		published, publishErr = batchapi.PublishResponseCapture(r.IntentDir, filepath.Join("evidence", c.IntentID, "responses"), c, batchapi.ClassificationCaptures)
		return publishErr
	})
	if err != nil {
		return c, &captureWriteError{err}
	}
	return published, nil
}

func (r *Runner) providerCreate(ctx context.Context, owner string, requests []batchapi.Request) (providerBatch, error) {
	var intent Submission
	if err := readRetainedFile(filepath.Join(r.IntentDir, "submissions", owner+".json"), &intent); err != nil {
		return providerBatch{}, err
	}
	identity, identified := r.Client.(interface{ AccountFingerprint() string })
	if !identified || !validID(intent.AccountFingerprint) || identity.AccountFingerprint() != intent.AccountFingerprint {
		return providerBatch{}, fmt.Errorf("provider response identity is unavailable")
	}
	refs := make([]providerRequestEvidence, 0, len(requests))
	for i := range requests {
		key, err := requestKey(&requests[i])
		if err != nil {
			return providerBatch{}, err
		}
		refs = append(refs, providerRequestEvidence{CustomID: requests[i].CustomID, RequestHash: key})
	}
	if err := verifyRequestScope(intent, refs); err != nil {
		return providerBatch{}, err
	}
	call, err := r.createCapture(ctx, owner, intent.AccountFingerprint, requests, refs)
	if err != nil {
		return providerBatch{}, err
	}
	callErr := call.err
	receipt, found, _, _, err := verifyReceipt(intent, nil, []batchapi.ResponseCapture{call.capture})
	if err != nil {
		return providerBatch{}, err
	}
	if !found {
		if callErr != nil {
			return providerBatch{}, callErr
		}
		return providerBatch{}, fmt.Errorf("provider create response cannot establish receipt")
	}
	return providerBatch{ID: receipt.ID, CreatedAt: receipt.SubmittedAt}, callErr
}

type capturedCall struct {
	capture batchapi.ResponseCapture
	err     error
}

func (r *Runner) createCapture(ctx context.Context, owner, account string, requests []batchapi.Request, refs []providerRequestEvidence) (capturedCall, error) {
	if r.version2() {
		client, ok := r.Client.(rawResponseClient)
		if !ok {
			return capturedCall{}, fmt.Errorf("provider response identity is unavailable")
		}
		raw, callErr := client.CreateResponse(ctx, requests)
		c := batchapi.CaptureFromResponse(owner, "", "create", account, raw)
		for _, ref := range refs {
			c.Requests = append(c.Requests, batchapi.CapturedRequest{CustomID: ref.CustomID, RequestHash: ref.RequestHash})
		}
		saved, err := r.publishResponse(c)
		if err != nil {
			return capturedCall{}, errors.Join(err, callErr)
		}
		return capturedCall{capture: saved, err: callErr}, nil
	}
	client, ok := r.Client.(rawBatchClient)
	if !ok {
		return capturedCall{}, fmt.Errorf("provider response identity is unavailable")
	}
	raw, status, callErr := client.CreateRaw(ctx, requests)
	if status == 0 && raw == nil {
		if callErr != nil {
			return capturedCall{}, callErr
		}
		return capturedCall{}, fmt.Errorf("provider create response is missing")
	}
	if raw == nil {
		raw = []byte{}
	}
	saved, err := r.captureBatchResponse(providerResponse{Owner: owner, Operation: "create", AccountFingerprint: account, Status: status, Requests: refs, Body: raw})
	if err != nil {
		return capturedCall{}, err
	}
	return capturedCall{capture: saved, err: callErr}, nil
}

func (r *Runner) providerGet(ctx context.Context, owner, batchID string) (providerBatch, error) {
	identity, identified := r.Client.(interface{ AccountFingerprint() string })
	if !identified || !validID(identity.AccountFingerprint()) {
		return providerBatch{}, fmt.Errorf("provider response identity is unavailable")
	}
	var raw []byte
	var status int
	var callErr error
	if r.version2() {
		client, ok := r.Client.(rawResponseClient)
		if !ok {
			return providerBatch{}, fmt.Errorf("provider response identity is unavailable")
		}
		response, err := client.GetResponse(ctx, batchID)
		c := batchapi.CaptureFromResponse(owner, "", "get", identity.AccountFingerprint(), response)
		c.ProviderJobID = batchID
		if _, publishErr := r.publishResponse(c); publishErr != nil {
			return providerBatch{}, errors.Join(publishErr, err)
		}
		if err == nil && !response.ReadComplete {
			err = fmt.Errorf("provider get response is incomplete")
		}
		raw, status, callErr = response.Body, response.Status, err
	} else {
		client, ok := r.Client.(rawBatchClient)
		if !ok {
			return providerBatch{}, fmt.Errorf("provider response identity is unavailable")
		}
		raw, status, callErr = client.GetRaw(ctx, batchID)
		if status != 0 || raw != nil {
			if raw == nil {
				raw = []byte{}
			}
			if _, err := r.captureBatchResponse(providerResponse{Owner: owner, Operation: "get", BatchID: batchID, AccountFingerprint: identity.AccountFingerprint(), Status: status, Body: raw}); err != nil {
				return providerBatch{}, err
			}
		}
	}
	if callErr != nil {
		return providerBatch{}, callErr
	}
	if status < 200 || status >= 300 {
		return providerBatch{}, fmt.Errorf("provider get response was not successful")
	}
	return decodeProviderBatch(raw, true, batchID)
}

func decodeProviderBatch(raw []byte, requireStatus bool, expected string) (providerBatch, error) {
	batch, err := batchapi.DecodeBatch(raw, requireStatus, expected)
	if err != nil {
		return providerBatch{}, fmt.Errorf("invalid provider batch response: %w", err)
	}
	return providerBatch{ID: batch.ID, CreatedAt: batch.CreatedAt, Status: string(batch.ProcessingStatus)}, nil
}

func readProviderResponses(dir, owner string) ([]batchapi.ResponseCapture, error) {
	evidence := filepath.Dir(filepath.Dir(dir))
	if filepath.Base(dir) != "responses" || filepath.Base(filepath.Dir(dir)) != owner || filepath.Base(evidence) != "evidence" {
		return nil, fmt.Errorf("invalid provider response capture path")
	}
	root, rel := filepath.Dir(evidence), filepath.Join("evidence", owner, "responses")
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read provider response captures: %w", err)
	}
	var records []batchapi.ResponseCapture
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !validID(id) || !file.Type().IsRegular() {
			return nil, fmt.Errorf("invalid provider response capture path")
		}
		response, readErr := batchapi.ReadResponseCapture(root, filepath.Join(rel, file.Name()), batchapi.ClassificationCaptures)
		if readErr != nil {
			return nil, fmt.Errorf("invalid provider response capture: %w", readErr)
		}
		if response.IntentID != owner {
			return nil, fmt.Errorf("invalid provider response capture")
		}
		if response.Operation == "get" && response.Status >= 200 && response.Status < 300 {
			observed, identified, identityErr := batchapi.ObservedBatchIdentity(response.Body)
			if identityErr != nil {
				return nil, fmt.Errorf("invalid retained provider get identity: %w", identityErr)
			}
			if identified && observed != response.ProviderJobID {
				return nil, fmt.Errorf("retained provider get batch identity differs")
			}
		}
		records = append(records, response)
	}
	return records, nil
}

func inspectProviderResponses(dir, owner string) error {
	_, err := readProviderResponses(dir, owner)
	return err
}

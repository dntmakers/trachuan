package batchapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

type endlessBody struct {
	served int64
	failAt int64
}

func (b *endlessBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	b.served += int64(len(p))
	if b.failAt > 0 && b.served >= b.failAt {
		return len(p), errors.New("synthetic read failure")
	}
	return len(p), nil
}

func (*endlessBody) Close() error { return nil }

func middlewareResponse(t *testing.T, body io.ReadCloser, limit int64) (RawResponse, *http.Response, error) {
	t.Helper()
	raw := RawResponse{ReadErrorClass: ReadTransportError}
	request, err := http.NewRequest(http.MethodPost, "https://api.invalid/v1/messages/batches", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, callErr := captureResponse(&raw, limit)(request, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: syntheticHeader("req_bounded"), Body: body}, nil
	})
	return raw, response, callErr
}

func TestCaptureResponse_BodyAtTheBoundIsComplete(t *testing.T) {
	raw, response, err := middlewareResponse(t, io.NopCloser(strings.NewReader(strings.Repeat("x", 16))), 16)
	if err != nil || !raw.ReadComplete || raw.BodyTooLarge || len(raw.Body) != 16 || raw.Status != 200 || raw.RequestID != "req_bounded" {
		t.Fatalf("response %+v error %v", raw, err)
	}
	if forwarded, readErr := io.ReadAll(response.Body); readErr != nil || len(forwarded) != 0 {
		t.Fatalf("successful body forwarded again: %d bytes error %v", len(forwarded), readErr)
	}
}

func TestCaptureResponse_BodyOneByteOverTheBoundIsDropped(t *testing.T) {
	raw, _, err := middlewareResponse(t, io.NopCloser(strings.NewReader(strings.Repeat("x", 17))), 16)
	if !errors.Is(err, ErrCaptureTooLarge) || raw.ReadComplete || !raw.BodyTooLarge || raw.ReadErrorClass != ReadError || raw.Body == nil || len(raw.Body) != 0 || raw.Status != 200 || raw.RequestID != "req_bounded" {
		t.Fatalf("response %+v error %v", raw, err)
	}
}

func TestCaptureResponse_OverflowWithReadErrorStaysOversized(t *testing.T) {
	body := &endlessBody{failAt: 17}
	raw, _, err := middlewareResponse(t, body, 16)
	if !errors.Is(err, ErrCaptureTooLarge) || !raw.BodyTooLarge || raw.ReadErrorClass != ReadError || len(raw.Body) != 0 || body.served > 17 {
		t.Fatalf("served %d response %+v error %v", body.served, raw, err)
	}
	short := &endlessBody{failAt: 8}
	raw, _, err = middlewareResponse(t, io.NopCloser(io.LimitReader(short, 8)), 16)
	if err == nil || errors.Is(err, ErrCaptureTooLarge) || raw.BodyTooLarge || raw.ReadComplete || raw.ReadErrorClass != ReadError || len(raw.Body) != 8 {
		t.Fatalf("read error under the bound %+v error %v", raw, err)
	}
}

func TestSDK_HugeStreamedBodyIsReadWithinTheEnvelopeBound(t *testing.T) {
	limit := int64(captureBodyLimit(maxCaptureBytes))
	for name, call := range map[string]func(SDK) (int, []byte, error){
		"create": func(s SDK) (int, []byte, error) {
			raw, status, err := s.CreateRaw(context.Background(), []Request{{CustomID: "synthetic", Params: anthropic.MessageNewParams{Model: "claude-haiku-5-5", MaxTokens: 1}}})
			return status, raw, err
		},
		"get": func(s SDK) (int, []byte, error) {
			raw, status, err := s.GetRaw(context.Background(), "batch_synthetic")
			return status, raw, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			body := &endlessBody{}
			s := responseSDK(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: syntheticHeader("req_huge"), Body: body}, nil
			})
			status, raw, err := call(s)
			if !errors.Is(err, ErrCaptureTooLarge) || status != 200 || raw == nil || len(raw) != 0 || body.served > limit+1 {
				t.Fatalf("served %d of bound %d, status %d, %d bytes, error %v", body.served, limit, status, len(raw), err)
			}
		})
	}
}

func TestCaptureBodyLimit_WorstCaseEnvelopePublishes(t *testing.T) {
	bound := captureBodyLimit(maxCaptureBytes)
	if bound <= 0 || bound%3 != 0 || 4*bound/3+captureReserve > maxCaptureBytes {
		t.Fatalf("body bound %d leaves no room for reserve %d", bound, captureReserve)
	}
	root := t.TempDir()
	c := ResponseCapture{IntentID: strings.Repeat("a", 32), CaptureID: strings.Repeat("b", 32), Operation: "create", AccountFingerprint: strings.Repeat("c", 32), Status: 599, Body: []byte(strings.Repeat("x", int(bound))), ReadErrorClass: ReadTransportError, RequestID: strings.Repeat("r", 128)}
	c.Requests = make([]CapturedRequest, maxCaptureRequests)
	for i := range c.Requests {
		id := fmt.Sprintf("%064d", i)
		c.Requests[i] = CapturedRequest{CustomID: id, RequestHash: strings.Repeat("d", 64)}
	}
	got, err := PublishResponseCapture(root, captureDir, c, ClassificationCaptures)
	if err != nil || int64(len(got.Body)) != bound || len(got.Requests) != maxCaptureRequests {
		t.Fatalf("worst-case capture: %d bytes, %d requests, error %v", len(got.Body), len(got.Requests), err)
	}
	info, err := os.Stat(filepath.Join(root, captureDir, c.CaptureID+".json"))
	if err != nil || info.Size() > maxCaptureBytes {
		t.Fatalf("envelope size %d error %v", info.Size(), err)
	}
	c.Body = append(c.Body, 'x')
	if _, err = encodeResponseCapture(c, ClassificationCaptures, maxCaptureBytes); !errors.Is(err, ErrCaptureTooLarge) {
		t.Fatalf("body over the bound encoded: %v", err)
	}
	c.Requests = append(c.Requests, CapturedRequest{CustomID: "extra", RequestHash: strings.Repeat("d", 64)})
	c.Body = c.Body[:1]
	if _, err = encodeResponseCapture(c, ClassificationCaptures, maxCaptureBytes); err == nil {
		t.Fatal("request list over the provider limit encoded")
	}
}

func TestCaptureResponse_RealBoundAcceptsTheBoundAndRefusesOneMore(t *testing.T) {
	bound := captureBodyLimit(maxCaptureBytes)
	for _, size := range []int64{bound, bound + 1} {
		s := responseSDK(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: syntheticHeader("req_bound"), Body: io.NopCloser(io.LimitReader(&endlessBody{}, size))}, nil
		})
		got, err := s.GetResponse(context.Background(), "batch_synthetic")
		over := size > bound
		if errors.Is(err, ErrCaptureTooLarge) != over || got.BodyTooLarge != over || got.ReadComplete == over || (!over && int64(len(got.Body)) != bound) || (over && len(got.Body) != 0) {
			t.Fatalf("size %d: %d bytes complete %v too large %v error %v", size, len(got.Body), got.ReadComplete, got.BodyTooLarge, err)
		}
	}
}

func TestResponseCapture_ProviderJobIDIsBounded(t *testing.T) {
	for _, id := range []string{strings.Repeat("j", 129), "batch synthetic", "batch\u003c"} {
		c := getCapture("26262626262626262626262626262626")
		c.ProviderJobID = id
		if _, err := encodeResponseCapture(c, OCRCaptures, maxCaptureBytes); err == nil {
			t.Fatalf("provider job id %q encoded", id)
		}
	}
}

func TestPublishResponseCapture_OversizedResponseWritesNothing(t *testing.T) {
	root := t.TempDir()
	c := getCapture("25252525252525252525252525252525")
	c.Body, c.ReadComplete, c.ReadErrorClass, c.BodyTooLarge = []byte{}, false, ReadError, true
	if _, err := PublishResponseCapture(root, captureDir, c, OCRCaptures); !errors.Is(err, ErrCaptureTooLarge) {
		t.Fatalf("oversized response published: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, captureDir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("capture directory created: %v", err)
	}
}

func TestReadBounded_NeverReadsPastTheLimit(t *testing.T) {
	body := &endlessBody{}
	data, overflow, err := readBounded(body, 1000)
	if err != nil || !overflow || data != nil || body.served > 1001 {
		t.Fatalf("served %d overflow %v bytes %d error %v", body.served, overflow, len(data), err)
	}
	data, overflow, err = readBounded(strings.NewReader("exact"), 5)
	if err != nil || overflow || string(data) != "exact" {
		t.Fatalf("overflow %v data %q error %v", overflow, data, err)
	}
}

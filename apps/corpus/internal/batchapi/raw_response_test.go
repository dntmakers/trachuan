package batchapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

func responseSDK(f transportFunc) SDK {
	return SDK{Client: anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithAPIKey("synthetic"), option.WithMaxRetries(0), option.WithHTTPClient(&http.Client{Transport: f}))}
}

func syntheticHeader(requestID string) http.Header {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	if requestID != "" {
		h.Set("request-id", requestID)
	}
	return h
}

func TestSDK_ResponseCompleteJSONBeforeReadErrorIsIncomplete(t *testing.T) {
	body := `{"id":"batch_synthetic","processing_status":"in_progress"}`
	s := responseSDK(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: syntheticHeader("req_synthetic"), Body: interruptedBody{strings.NewReader(body)}}, nil
	})
	got, err := s.GetResponse(context.Background(), "batch_synthetic")
	if err == nil || got.ReadComplete || got.ReadErrorClass != ReadError || got.Status != 200 || string(got.Body) != body || got.RequestID != "req_synthetic" {
		t.Fatalf("response %+v error %v", got, err)
	}
}

func TestSDK_ResponseRecordsTransportCompleteness(t *testing.T) {
	transportErr := errors.New("synthetic transport failure")
	for _, tc := range []struct {
		name, body, requestID, wantRequestID, class string
		status                                      int
		noResponse, complete, wantErr               bool
	}{
		{name: "complete", body: `{"id":"batch_synthetic","processing_status":"in_progress"}`, requestID: "req_synthetic", wantRequestID: "req_synthetic", class: ReadNone, status: 200, complete: true},
		{name: "empty EOF", class: ReadNone, status: 200, complete: true},
		{name: "complete error", body: `{"type":"error","error":{"type":"invalid_request_error","message":"synthetic"}}`, requestID: "req_rejected", wantRequestID: "req_rejected", class: ReadNone, status: 400, complete: true, wantErr: true},
		{name: "unsafe request id", body: `{}`, requestID: "req synthetic", class: ReadNone, status: 200, complete: true},
		{name: "long request id", body: `{}`, requestID: strings.Repeat("a", 129), class: ReadNone, status: 200, complete: true},
		{name: "no response", class: ReadTransportError, noResponse: true, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := responseSDK(func(*http.Request) (*http.Response, error) {
				if tc.noResponse {
					return nil, transportErr
				}
				return &http.Response{StatusCode: tc.status, Header: syntheticHeader(tc.requestID), Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			got, err := s.CreateResponse(context.Background(), []Request{{CustomID: "synthetic", Params: anthropic.MessageNewParams{Model: "claude-haiku-5-5", MaxTokens: 1}}})
			if (err != nil) != tc.wantErr || got.ReadComplete != tc.complete || got.ReadErrorClass != tc.class || got.Status != tc.status || got.RequestID != tc.wantRequestID || string(got.Body) != tc.body {
				t.Fatalf("response %+v error %v", got, err)
			}
			if tc.noResponse != (got.Body == nil) {
				t.Fatalf("body presence %v for no response %v", got.Body != nil, tc.noResponse)
			}
		})
	}
}

func TestCaptureResponse_ClassifiesMiddlewareOutcomes(t *testing.T) {
	transportErr := errors.New("synthetic transport failure")
	for _, tc := range []struct {
		name, class, body string
		response          *http.Response
		err               error
	}{
		{name: "missing body", class: ReadMissingBody, response: &http.Response{StatusCode: 200, Header: http.Header{}}},
		{name: "partial body with transport error", class: ReadTransportError, body: `{"id":"batch_synthetic"}`, response: &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":"batch_synthetic"}`))}, err: transportErr},
		{name: "duplicate request id", class: ReadNone, body: `{}`, response: &http.Response{StatusCode: 200, Header: http.Header{"Request-Id": {"req_a", "req_b"}}, Body: io.NopCloser(strings.NewReader(`{}`))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := RawResponse{ReadErrorClass: ReadTransportError}
			request, err := http.NewRequest(http.MethodGet, "https://api.invalid/v1/messages/batches/batch_synthetic", nil)
			if err != nil {
				t.Fatal(err)
			}
			response, callErr := captureResponse(&got, captureBodyLimit(maxCaptureBytes))(request, func(*http.Request) (*http.Response, error) { return tc.response, tc.err })
			if got.ReadErrorClass != tc.class || got.ReadComplete != (tc.class == ReadNone) || got.Status != 200 || got.RequestID != "" || string(got.Body) != tc.body {
				t.Fatalf("response %+v", got)
			}
			if tc.class != ReadNone && callErr == nil {
				t.Fatal("incomplete transport returned no error")
			}
			if response == nil || response.Body == nil {
				t.Fatal("response body was not replaced for the SDK")
			}
		})
	}
}

func TestSDK_RawAdaptersKeepResponseBytes(t *testing.T) {
	body := `{"id":"batch_partial"`
	s := responseSDK(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: syntheticHeader(""), Body: interruptedBody{strings.NewReader(body)}}, nil
	})
	raw, status, err := s.GetRaw(context.Background(), "batch_synthetic")
	if err == nil || status != 200 || string(raw) != body {
		t.Fatalf("status %d raw %q error %v", status, raw, err)
	}
	raw, status, err = s.CreateRaw(context.Background(), []Request{{CustomID: "synthetic", Params: anthropic.MessageNewParams{Model: "claude-haiku-5-5", MaxTokens: 1}}})
	if err == nil || status != 200 || string(raw) != body {
		t.Fatalf("status %d raw %q error %v", status, raw, err)
	}
}

func TestSDK_ResponseKeepsTheOnlyAttemptWhenTheClientRetries(t *testing.T) {
	calls := 0
	s := SDK{Client: anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithAPIKey("synthetic"), option.WithMaxRetries(2), option.WithHTTPClient(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			return nil, errors.New("synthetic connection reset")
		}
		return &http.Response{StatusCode: 500, Header: syntheticHeader("req_first"), Body: io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"api_error","message":"synthetic"}}`))}, nil
	})}))}
	for name, call := range map[string]func() (RawResponse, error){
		"create": func() (RawResponse, error) {
			return s.CreateResponse(context.Background(), []Request{{CustomID: "synthetic", Params: anthropic.MessageNewParams{Model: "claude-haiku-5-5", MaxTokens: 1}}})
		},
		"get": func() (RawResponse, error) { return s.GetResponse(context.Background(), "batch_synthetic") },
	} {
		calls = 0
		got, err := call()
		if err == nil || calls != 1 || got.Status != 500 || got.RequestID != "req_first" || !got.ReadComplete || !strings.Contains(string(got.Body), "api_error") {
			t.Fatalf("%s: calls %d response %+v error %v", name, calls, got, err)
		}
	}
}

type cancelingBody struct {
	first  string
	sent   bool
	cancel context.CancelFunc
	ctx    context.Context
}

func (b *cancelingBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, b.first), nil
	}
	b.cancel()
	return 0, b.ctx.Err()
}

func (*cancelingBody) Close() error { return nil }

func TestSDK_ResponseCanceledMidReadKeepsPartialBytes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	partial := `{"id":"batch_synthetic","processing_status":"in_progress"`
	s := responseSDK(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: syntheticHeader("req_synthetic"), Body: &cancelingBody{first: partial, cancel: cancel, ctx: ctx}}, nil
	})
	got, err := s.GetResponse(ctx, "batch_synthetic")
	if err == nil || got.ReadComplete || got.ReadErrorClass != ReadError || got.Status != 200 || string(got.Body) != partial || got.RequestID != "req_synthetic" {
		t.Fatalf("response %+v error %v", got, err)
	}
}

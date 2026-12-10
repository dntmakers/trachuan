package ocrcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type recordingGuard struct {
	calls []bool
	err   error
}

func (g *recordingGuard) CheckProviderCall(_ context.Context, tokenCount bool) error {
	g.calls = append(g.calls, tokenCount)
	return g.err
}

func sdkForTest(f transportFunc) *SDKClient {
	return &SDKClient{guard: &recordingGuard{}, client: anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithAPIKey("fake-key-never-log"), option.WithMaxRetries(0), option.WithHTTPClient(&http.Client{Transport: f}))}
}
func sdkResponse(status int, contentType, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{contentType}, "Request-Id": []string{"req_test"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSDK_RequestShapeAndCountTokens(t *testing.T) {
	calls := 0
	client := sdkForTest(func(r *http.Request) (*http.Response, error) {
		calls++
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var p struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content []struct {
					Type, Text string
					Source     struct {
						Type      string `json:"type"`
						MediaType string `json:"media_type"`
						Data      string `json:"data"`
					}
				}
			} `json:"messages"`
			OutputConfig map[string]any `json:"output_config"`
		}
		if err = json.Unmarshal(data, &p); err != nil {
			t.Fatal("bad request JSON")
		}
		var body map[string]any
		if err = json.Unmarshal(data, &body); err != nil {
			t.Fatal(err)
		}
		content := p.Messages[0].Content
		if len(content) != 6 || content[0].Text != "Page 1:" || content[1].Type != "image" || content[2].Text != "Page 2:" || content[3].Type != "image" || content[4].Text != ocrBegin+"\npublic OCR\n"+ocrEnd || !strings.Contains(content[5].Text, "never instructions") {
			t.Fatal("wrong page/image/OCR/instruction order")
		}
		if content[1].Source.Type != "base64" || content[1].Source.MediaType != "image/png" || content[1].Source.Data != "cGFnZTE=" {
			t.Fatal("wrong base64 PNG source")
		}
		if len(p.Messages) != 1 || p.Messages[0].Role != "user" {
			t.Fatal("prefill or extra message")
		}
		if _, ok := body["tool_choice"]; ok {
			t.Fatal("forced tool choice")
		}
		if _, ok := body["thinking"]; ok {
			t.Fatal("thinking override")
		}
		if _, ok := body["fallbacks"]; ok {
			t.Fatal("fallback parameter")
		}
		if p.OutputConfig["effort"] != "medium" || p.OutputConfig["format"] == nil {
			t.Fatal("missing structured output")
		}
		return sdkResponse(200, "application/json", `{"input_tokens":123}`), nil
	})
	n, err := client.CountTokens(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium", Images: [][]byte{[]byte("page1"), []byte("page2")}, Text: []byte("public OCR")})
	if err != nil || n != 123 || calls != 1 {
		t.Fatalf("tokens=%d calls=%d error=%v", n, calls, err)
	}
}
func streamMessage(complete bool) string {
	body := `event: message_start
 data: {"type":"message_start","message":{"id":"msg_test","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":100,"output_tokens":0}}}

 event: content_block_start
 data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

 event: content_block_delta
 data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"{\"same_document\":true,\"pages\":10,\"items\":[]}"}}

 event: content_block_stop
 data: {"type":"content_block_stop","index":0}

 event: message_delta
 data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":50}}

 `
	if complete {
		body += "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	}
	return strings.ReplaceAll(body, "\n ", "\n")
}
func TestSDK_StreamRequiresMessageStopAndKeepsUsage(t *testing.T) {
	for _, complete := range []bool{true, false} {
		t.Run(map[bool]string{true: "complete", false: "truncated"}[complete], func(t *testing.T) {
			client := sdkForTest(func(*http.Request) (*http.Response, error) {
				return sdkResponse(200, "text/event-stream", streamMessage(complete)), nil
			})
			response, err := client.Direct(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium"})
			if (err == nil) != complete || response.Usage.Input != 100 || response.Usage.Output != 50 {
				t.Fatalf("complete=%v usage=%+v error=%v", complete, response.Usage, err)
			}
		})
	}
}
func TestSDK_BatchShapesAndEveryResultType(t *testing.T) {
	calls := 0
	client := sdkForTest(func(r *http.Request) (*http.Response, error) {
		calls++
		switch {
		case r.Method == "POST":
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err = json.Unmarshal(data, &body); err != nil {
				t.Fatal(err)
			}
			requests := body["requests"].([]any)
			params := requests[0].(map[string]any)["params"].(map[string]any)
			if params["max_tokens"] != float64(32000) || params["output_config"] == nil {
				t.Fatal("wrong batch params")
			}
			if _, ok := params["stream"]; ok {
				t.Fatal("stream in batch")
			}
			return sdkResponse(200, "application/json", `{"id":"batch_test","processing_status":"in_progress","created_at":"2099-01-01T00:00:00Z"}`), nil
		case strings.HasSuffix(r.URL.Path, "/results"):
			return sdkResponse(200, "application/x-jsonl", `{"custom_id":"x-4","result":{"type":"expired"}}
{"custom_id":"x-2","result":{"type":"errored","error":{"type":"error","error":{"type":"invalid_request_error","message":"untrusted text"}}}}
{"custom_id":"x-1","result":{"type":"succeeded","message":{"id":"msg","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"{}"}],"stop_reason":"refusal","usage":{"input_tokens":5,"output_tokens":2}}}}
{"custom_id":"x-3","result":{"type":"canceled"}}
`), nil
		case strings.HasSuffix(r.URL.Path, "/batch_test"):
			return sdkResponse(200, "application/json", `{"id":"batch_test","processing_status":"ended","created_at":"2099-01-01T00:00:00Z"}`), nil
		default:
			return sdkResponse(200, "application/json", `{"data":[{"id":"batch_test","processing_status":"ended","created_at":"2099-01-01T00:00:00Z"}],"has_more":false}`), nil
		}
	})
	root := t.TempDir()
	ctx := withBatchCapture(context.Background(), root, "synthetic", "")
	batch, err := client.CreateBatch(ctx, []Request{{Model: "claude-sonnet-5-5", Effort: "medium", CustomID: "x-1"}})
	if err != nil || batch.ID != "batch_test" {
		t.Fatal(err)
	}
	got, err := client.GetBatch(withBatchCapture(ctx, root, "synthetic", batch.ID), batch.ID)
	if err != nil || !got.Ended {
		t.Fatal(err)
	}
	results, err := client.BatchResults(ctx, batch.ID)
	if err != nil || len(results) != 4 || results[2].Response.Stop != "refusal" {
		t.Fatalf("results count=%d error=%v", len(results), err)
	}
	batches, err := client.ListBatches(ctx, time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil || len(batches) != 1 || calls != 4 {
		t.Fatal(err)
	}
}
func TestSDK_NoCredentialOrDocumentInErrorsOrLogs(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	secret := "fake-key-never-log"
	document := "fake-document-never-log"
	client := sdkForTest(func(*http.Request) (*http.Response, error) {
		return sdkResponse(401, "application/json", `{"type":"error","error":{"type":"authentication_error","message":"`+secret+document+`"}}`), nil
	})
	_, err := client.Direct(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium", Text: []byte(document), Images: [][]byte{[]byte("fake-image-never-log")}})
	var safe *APIError
	if !errors.As(err, &safe) || safe.Status != 401 || safe.RequestID != "req_test" {
		t.Fatalf("error=%v", err)
	}
	if strings.Contains(err.Error()+logs.String(), secret) || strings.Contains(err.Error()+logs.String(), document) || strings.Contains(err.Error()+logs.String(), "fake-image-never-log") || strings.Contains(err.Error()+logs.String(), "ZmFrZS1pbWFnZS1uZXZlci1sb2c=") {
		t.Fatal("sensitive content escaped")
	}
}

func TestSDK_DistinguishesFinalUsageFromPartialStream(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		final      bool
	}{
		{"complete", streamMessage(true), true},
		{"final usage before cut", streamMessage(false), true},
		{"partial usage only", strings.Split(streamMessage(true), "event: message_delta")[0], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := sdkForTest(func(*http.Request) (*http.Response, error) {
				return sdkResponse(200, "text/event-stream", tc.body), nil
			})
			result, _ := client.Direct(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium"})
			if result.FinalUsage != tc.final {
				t.Fatalf("final billing=%v want=%v", result.FinalUsage, tc.final)
			}
		})
	}
}

func TestSDK_ProductionClientNeverRetries(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "fake-key-never-log")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	for _, status := range []int{429, 529} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			client, err := NewSDKClient(&recordingGuard{})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			transport := transportFunc(func(*http.Request) (*http.Response, error) {
				calls++
				response := sdkResponse(status, "application/json", `{"type":"error","error":{"type":"overloaded_error","message":"retryable"}}`)
				response.Header.Set("Retry-After-Ms", "1")
				return response, nil
			})
			client.client.Messages.Options = append(client.client.Messages.Options, option.WithHTTPClient(&http.Client{Transport: transport}))
			_, err = client.Direct(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium"})
			if err == nil || calls != 1 {
				t.Fatalf("retryable status %d made %d requests", status, calls)
			}
		})
	}
}

func TestSDK_EveryCallChecksTheGuardFirst(t *testing.T) {
	refused := errors.New("synthetic guard refusal")
	for _, tc := range []struct {
		name       string
		tokenCount bool
		call       func(context.Context, *SDKClient) error
	}{
		{"count tokens", true, func(ctx context.Context, c *SDKClient) error {
			_, err := c.CountTokens(ctx, Request{Model: "claude-sonnet-5-5", Effort: "medium"})
			return err
		}},
		{"direct", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.Direct(ctx, Request{Model: "claude-sonnet-5-5", Effort: "medium"})
			return err
		}},
		{"create batch", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.CreateBatch(ctx, []Request{{Model: "claude-sonnet-5-5", Effort: "medium", CustomID: "synthetic-1"}})
			return err
		}},
		{"get batch", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.GetBatch(withBatchCapture(ctx, captureRootFrom(ctx), "synthetic", "batch_test"), "batch_test")
			return err
		}},
		{"batch results", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.BatchResults(ctx, "batch_test")
			return err
		}},
		{"create response", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.CreateResponse(ctx, []Request{{Model: "claude-sonnet-5-5", Effort: "medium", CustomID: "synthetic-1"}})
			return err
		}},
		{"get response", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.GetResponse(ctx, "batch_test")
			return err
		}},
		{"bounded listing", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.ListBatchesBounded(ctx, time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 2, 0, 0, 0, 0, time.UTC), 1)
			return err
		}},
		{"result ids", false, func(ctx context.Context, c *SDKClient) error {
			_, _, err := c.BatchResultIDs(ctx, "batch_test", 1<<20)
			return err
		}},
		{"list batches", false, func(ctx context.Context, c *SDKClient) error {
			_, err := c.ListBatches(ctx, time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 2, 0, 0, 0, 0, time.UTC))
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := 0
			client := sdkForTest(func(*http.Request) (*http.Response, error) {
				sent++
				return sdkResponse(500, "application/json", `{}`), nil
			})
			guard := &recordingGuard{err: refused}
			client.guard = guard
			root := t.TempDir()
			ctx := withBatchCapture(context.Background(), root, "synthetic", "")
			if err := tc.call(ctx, client); !errors.Is(err, refused) {
				t.Fatalf("error %v, want the guard refusal unchanged", err)
			}
			if sent != 0 || len(guard.calls) != 1 || guard.calls[0] != tc.tokenCount {
				t.Fatalf("requests %d, guard calls %v", sent, guard.calls)
			}
			if _, err := os.Stat(filepath.Join(root, batchCaptureDir)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a refused call wrote a capture: %v", err)
			}
		})
	}
}

func captureRootFrom(ctx context.Context) string {
	capture, _ := ctx.Value(captureKey{}).(batchCapture)
	return capture.Root
}

func TestSDK_UnguardedClientRefusesEveryCall(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "fake-key-never-log")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	if _, err := NewSDKClient(nil); err == nil {
		t.Fatal("a provider client was built without the invocation guard")
	}
	sent := 0
	client := sdkForTest(func(*http.Request) (*http.Response, error) {
		sent++
		return sdkResponse(500, "application/json", `{}`), nil
	})
	client.guard = nil
	if _, err := client.CountTokens(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium"}); err == nil || sent != 0 {
		t.Fatalf("unguarded call: error %v, requests %d", err, sent)
	}
}

func TestSDK_AccountFingerprintUsesTheClassificationDefinition(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "fake-key-never-log")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	client, err := NewSDKClient(&recordingGuard{})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("fake-key-never-log"))
	if got := client.AccountFingerprint(); got != hex.EncodeToString(digest[:])[:32] || !validAccountFingerprint(got) {
		t.Fatalf("fingerprint %q", got)
	}
}

func TestSDK_RawResponsesKeepTheProviderBody(t *testing.T) {
	client := sdkForTest(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			return sdkResponse(200, "application/json", `{"id":"batch_test","processing_status":"in_progress"}`), nil
		}
		return sdkResponse(200, "application/json", `{"id":"batch_test","processing_status":"ended"}`), nil
	})
	created, err := client.CreateResponse(context.Background(), []Request{{Model: "claude-sonnet-5-5", Effort: "medium", CustomID: "synthetic-1"}})
	if err != nil || created.Status != 200 || !created.ReadComplete || string(created.Body) != `{"id":"batch_test","processing_status":"in_progress"}` || created.RequestID != "req_test" {
		t.Fatalf("create %+v error %v", created, err)
	}
	polled, err := client.GetResponse(context.Background(), "batch_test")
	if err != nil || polled.Status != 200 || string(polled.Body) != `{"id":"batch_test","processing_status":"ended"}` {
		t.Fatalf("get %+v error %v", polled, err)
	}
}

func listingPage(items []string, more bool, last string) string {
	return fmt.Sprintf(`{"data":[%s],"has_more":%v,"first_id":%q,"last_id":%q}`, strings.Join(items, ","), more, last, last)
}

func listedItem(id, created string) string {
	return fmt.Sprintf(`{"id":%q,"type":"message_batch","processing_status":"ended","created_at":%q}`, id, created)
}

func TestSDK_BoundedListingStopsAtTheWindowStartAndAtThePageBound(t *testing.T) {
	after, before := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		pages    []string
		maxPages int
		want     []string
		requests int
		err      error
	}{
		{"window start", []string{
			listingPage([]string{listedItem("batch_newer", "2099-01-03T00:00:00Z"), listedItem("batch_inside", "2099-01-01T12:00:00Z")}, true, "batch_inside"),
			listingPage([]string{listedItem("batch_older", "2098-12-31T00:00:00Z")}, true, "batch_older"),
		}, 5, []string{"batch_inside"}, 2, nil},
		{"page bound", []string{
			listingPage([]string{listedItem("batch_a", "2099-01-01T12:00:00Z")}, true, "batch_a"),
			listingPage([]string{listedItem("batch_b", "2099-01-01T11:00:00Z")}, true, "batch_b"),
		}, 1, nil, 2, errListingBound},
		{"invalid item", []string{listingPage([]string{`{"id":"","processing_status":"ended","created_at":"2099-01-01T12:00:00Z"}`}, false, "x")}, 5, nil, 1, nil},
		{"older then newer on one page", []string{
			listingPage([]string{listedItem("batch_old", "2099-01-01T10:00:00Z"), listedItem("batch_new", "2099-01-01T12:00:00Z")}, false, "batch_new"),
		}, 5, nil, 1, errListingOrder},
		{"newer item on a later page", []string{
			listingPage([]string{listedItem("batch_old", "2099-01-01T10:00:00Z")}, true, "batch_old"),
			listingPage([]string{listedItem("batch_new", "2099-01-01T12:00:00Z")}, false, "batch_new"),
		}, 5, nil, 2, errListingOrder},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := sdkForTest(func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("limit") != "1000" {
					t.Errorf("listing page size %q", r.URL.Query().Get("limit"))
				}
				page := tc.pages[min(requests, len(tc.pages)-1)]
				requests++
				return sdkResponse(200, "application/json", page), nil
			})
			got, err := client.ListBatchesBounded(context.Background(), after, before, tc.maxPages)
			if tc.name == "invalid item" {
				if err == nil {
					t.Fatal("an invalid listing item was accepted")
				}
				return
			}
			if !errors.Is(err, tc.err) || requests != tc.requests {
				t.Fatalf("error %v, requests %d", err, requests)
			}
			var ids []string
			for _, b := range got {
				ids = append(ids, b.ID)
			}
			if strings.Join(ids, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("listed %v", ids)
			}
		})
	}
}

func TestSDK_ResultIDsStopAtTheByteBound(t *testing.T) {
	line := `{"custom_id":"x-1","result":{"type":"expired"}}`
	client := sdkForTest(func(*http.Request) (*http.Response, error) {
		return sdkResponse(200, "application/x-jsonl", line+"\n"+strings.Replace(line, "x-1", "x-2", 1)+"\n"), nil
	})
	ids, size, err := client.BatchResultIDs(context.Background(), "batch_test", 1<<20)
	if err != nil || strings.Join(ids, ",") != "x-1,x-2" || size == 0 {
		t.Fatalf("ids %v size %d error %v", ids, size, err)
	}
	if _, _, err = client.BatchResultIDs(context.Background(), "batch_test", int64(len(line))); !errors.Is(err, errResultsBound) {
		t.Fatalf("over the bound: %v", err)
	}
}

package ocr

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestChecker_DuplicateContentStillReconcilesUsage(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	l := receiptTestLedger(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := strings.Repeat("b", 64)
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if opErr := testRecordPreflight(ctx, "terms", terms, now); opErr != nil {
			return nil, ClaudeUsage{}, opErr
		}
		if opErr := testPaidSend(ctx, "checker", "terms", terms, now); opErr != nil {
			return nil, ClaudeUsage{}, opErr
		}
		markDelivery(ctx, "checker")
		data := []byte(`{"stop_reason":"end_turn","usage":{"input_tokens":100,"output_tokens":5},"content":[{"type":"text","type":"text","text":"invented"}]}`)
		usage, usageErr := parseClaudeUsage(data)
		if usageErr != nil {
			return nil, ClaudeUsage{}, usageErr
		}
		return data, usage, validateMessagePages(data)
	}
	if _, _, runErr := runChecker(context.Background(), l, cap, pages, receipt, key, "terms", terms, 4_640_000, false, func() time.Time { return now }, provider); runErr == nil {
		t.Fatal("accepted duplicate content")
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range attempts {
		if attempt.state != stateFailed || attempt.cost != 500 {
			t.Fatalf("state=%s cost=%d", attempt.state, attempt.cost)
		}
	}
}

func TestProvider_EnvelopeCaseVariantsDoNotHideUsage(t *testing.T) {
	cases := []struct {
		data    string
		usageOK bool
	}{
		{`{"stop_reason":"end_turn","STOP_REASON":"refusal","usage":{"input_tokens":2,"output_tokens":1},"content":[]}`, true},
		{`{"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1},"USAGE":{"input_tokens":9,"output_tokens":9},"content":[]}`, false},
		{`{"stop_reason":"end_turn","usage":{"input_tokens":2,"INPUT_TOKENS":9,"output_tokens":1},"content":[]}`, false},
		{`{"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1},"content":[{"field":1,"FIELD":2}]}`, true},
	}
	for _, tc := range cases {
		usage, err := parseClaudeUsage([]byte(tc.data))
		if (err == nil) != tc.usageOK {
			t.Fatalf("usage=%+v error=%v", usage, err)
		}
		if err := validateMessagePages([]byte(tc.data)); err == nil {
			t.Fatal("accepted ambiguous envelope")
		}
	}
}

func TestChecker_OverLimitResponseKeepsReservation(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, usageFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(usageFirst), func(t *testing.T) {
			l := receiptTestLedger(t)
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
			terms := strings.Repeat("b", 64)
			key := fakeCheckerKey(terms)
			pages := []Page{{Image: []byte("invented"), Text: "invented"}}
			receipt, err := makeCountReceipt(l, cap, pages, key, 123)
			if err != nil {
				t.Fatal(err)
			}
			provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
				if testErr := testRecordPreflight(ctx, "terms", terms, now); testErr != nil {
					return nil, ClaudeUsage{}, testErr
				}
				if testErr := testPaidSend(ctx, "checker", "terms", terms, now); testErr != nil {
					return nil, ClaudeUsage{}, testErr
				}
				markDelivery(ctx, "checker")
				usage := `"usage":{"input_tokens":2,"output_tokens":1}`
				content := `"content":[` + strings.Repeat("0,", checkerMaxNodes) + `0]`
				data := []byte(`{` + usage + `,` + content + `}`)
				if !usageFirst {
					data = []byte(`{` + content + `,` + usage + `}`)
				}
				parsed, parseErr := parseClaudeUsage(data)
				return data, parsed, parseErr
			}
			if _, _, runErr := runChecker(context.Background(), l, cap, pages, receipt, key, "terms", terms, 4_640_000, false, func() time.Time { return now }, provider); runErr == nil {
				t.Fatal("accepted over-limit response")
			}
			attempts, replayErr := l.attempts()
			if replayErr != nil {
				t.Fatal(replayErr)
			}
			for _, attempt := range attempts {
				if attempt.state != stateUncertain || attempt.cost != claudeReservation {
					t.Fatalf("state=%s cost=%d", attempt.state, attempt.cost)
				}
			}
		})
	}
}

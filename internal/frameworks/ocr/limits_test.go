package ocr

import (
	"bytes"
	"context"
	"testing"
)

func TestRequestLimits_RefuseOversizedInputs(t *testing.T) {
	if _, err := claudeBody(make([]Page, 501), false); err == nil {
		t.Fatal("accepted too many pages")
	}
	if _, err := claudeBody([]Page{{Image: bytes.Repeat([]byte{'x'}, 7_000_001)}}, false); err == nil {
		t.Fatal("accepted oversized image")
	}
	if err := checkWireSize("vision", 10_000_001); err == nil {
		t.Fatal("accepted oversized Vision body")
	}
	if err := checkWireSize("claude", 100_000_001); err == nil {
		t.Fatal("accepted oversized checker body")
	}
	c := &Client{}
	if _, err := c.Recognize(context.Background(), bytes.Repeat([]byte{'x'}, 7_000_001)); err == nil {
		t.Fatal("accepted oversized Vision image")
	}
}

package fixture

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_CompletionRoundTrip(t *testing.T) {
	cfg, fetch, store, _, _, manifest := configForTest()
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("valid"), WireBytes: 5, ExpandedBytes: 5}}
	_, _, _, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.completions) != 1 {
		t.Fatal("missing completion")
	}
	var line manifestLine
	if err = json.Unmarshal(manifest.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	c := store.completions[0]
	if line.ElapsedMS != c.Elapsed.Milliseconds() || line.Sent != c.Sent || line.Status != int(*c.Status) || line.WireBytes != c.WireBytes || line.ExpandedBytes != c.ExpandedBytes || line.Overrun != c.Overrun {
		t.Fatalf("line %+v completion %+v", line, c)
	}
}

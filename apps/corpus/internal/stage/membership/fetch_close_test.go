package membership

import (
	"strings"
	"testing"
)

func TestFetchCloseInputHash_Pin(t *testing.T) {
	hash := strings.Repeat("b", 64)
	items := []FetchCloseItem{{Key: "vn:vbpl:1", State: "done", SHA256: &hash}, {Key: "vn:vbpl:2", State: "gap"}}
	got, err := FetchCloseInputHash(strings.Repeat("a", 64), items)
	if err != nil || got != "e4d3a94681795eb1ac61b585c9e945e51e65f6c41dbdcb126b3bdcb411ad38a8" {
		t.Fatalf("hash=%s err=%v", got, err)
	}
}

package stage

import (
	"strings"
	"testing"
)

func TestComponentInputHash_Pins(t *testing.T) {
	registry, body := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if got := ComponentPresentInputHash(body, registry); got != "0b00df93d088b20114ad4ca7bf7673366779aa13668e7f1872e197d17cd0f7dd" {
		t.Fatalf("present input=%s", got)
	}
	if got := ComponentAbsentInputHash("vn:vbpl:2", registry); got != "d78f4d39a222073fe8697b2e86616395610bfeb194fa50c0ee1dcb27584e1b4b" {
		t.Fatalf("absent input=%s", got)
	}
}

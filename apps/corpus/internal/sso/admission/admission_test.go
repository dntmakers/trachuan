package admission

import (
	"context"
	"errors"
	"testing"
)

func TestSession_WindowClosed(t *testing.T) {
	if !errors.Is(ErrWindowClosed, context.DeadlineExceeded) {
		t.Fatal("window error must match context deadline")
	}
}

package admission

import (
	"context"
	"fmt"
)

var ErrWindowClosed = fmt.Errorf("window closed: %w", context.DeadlineExceeded)

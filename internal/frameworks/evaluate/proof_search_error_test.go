//go:build frameworksproof

package evaluate

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func TestProofSearchOutcome_AcceptsOnlyAnInvalidRequest(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"invalid request", t.Context(), serve.ErrInvalidRequest, true},
		{"cancelled run", cancelled, serve.ErrInvalidRequest, false},
		{"no error", t.Context(), nil, false},
		{"unavailable", t.Context(), serve.ErrUnavailable, false},
		{"rate limited", t.Context(), serve.ErrRateLimited, false},
		{"expired release", t.Context(), serve.ErrReleaseExpired, false},
		{"expired cursor", t.Context(), serve.ErrCursorExpired, false},
		{"cancelled search", t.Context(), context.Canceled, false},
		{"other", t.Context(), errors.New("invalid_request"), false},
		{"joined with unavailable", t.Context(), errors.Join(serve.ErrInvalidRequest, serve.ErrUnavailable), false},
		{"recorded cause", t.Context(), &engineCause{original: serve.ErrInvalidRequest, cause: errors.New("invented")}, false},
		{"wrapped", t.Context(), fmt.Errorf("invented: %w", serve.ErrInvalidRequest), false},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, ProofSearchOutcome(tc.ctx, tc.err)) })
	}
}

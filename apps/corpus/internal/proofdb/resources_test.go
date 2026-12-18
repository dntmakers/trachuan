//go:build frameworksproof

package proofdb

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResources_ClosesRemainingAfterPanic(t *testing.T) {
	var resources Resources
	closed := false
	require.NoError(t, resources.Register(func() error { closed = true; return nil }))
	require.NoError(t, resources.Register(func() error { panic("invented") }))
	require.ErrorIs(t, resources.close(), ErrCleanup)
	require.True(t, closed)
}

func TestResources_ClosesReverseOrderAndPreservesFailure(t *testing.T) {
	var resources Resources
	var order []int
	failure := errors.New("invented")
	require.NoError(t, resources.Register(func() error { order = append(order, 1); return failure }))
	require.NoError(t, resources.Register(func() error { order = append(order, 2); return nil }))
	require.ErrorIs(t, resources.close(), failure)
	require.Equal(t, []int{2, 1}, order)
	require.Error(t, resources.Register(func() error { return nil }))
}

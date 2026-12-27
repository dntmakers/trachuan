//go:build frameworksproof

package proof

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

type countingOCRCapture struct {
	failingOCRCapture
	verified *int
}

func (c countingOCRCapture) Verify(root string, reg *registry.Registry, bound map[string]string, selection int) error {
	*c.verified++
	return c.base.Verify(root, reg, bound, selection)
}

func TestOpenFrozen_ChecksEveryMemberBeforeUsingAny(t *testing.T) {
	f := newFreezeFixture(t)
	f.freeze(t)
	verified := 0
	f.env.OCRCapture = countingOCRCapture{failingOCRCapture{base: f.env.OCRCapture}, &verified}
	_, locks, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.NoError(t, err)
	locks.Close()
	require.Positive(t, verified)
	verified = 0
	f.stage(t, "holdout.json", `{"changed":true}`)
	_, _, err = OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.Equal(t, CodeInputChanged, Code(err))
	require.Zero(t, verified)
}

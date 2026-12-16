package cli

import (
	"context"
	"io"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func TestFrameworksBuild_TrialRetrievalFour(t *testing.T) {
	const flag = "--trial-retrieval-4"
	for _, tc := range []struct {
		args  []string
		code  int
		trial bool
		laws  int
	}{
		{[]string{"20990101"}, 0, false, 0},
		{[]string{"20990101", flag}, 0, true, 0},
		{[]string{flag, "20990101", "--law-release", "vn/20990101=/invented"}, 0, true, 1},
		{[]string{"20990101", flag, flag}, 2, false, 0},
		{[]string{"20990101", flag + "=false"}, 2, false, 0},
		{[]string{"20990101", "--trial-retrieval-3"}, 2, false, 0},
		{[]string{"20990101", "--law-release", flag}, 2, false, 0},
	} {
		var called bool
		code := runFrameworksBuildWith(t.Context(), tc.args, io.Discard, io.Discard, build.RunOptions{}, func(_ context.Context, rel string, opts build.RunOptions) error {
			called = true
			require.Equal(t, "20990101", rel)
			require.Len(t, opts.LawReleases, tc.laws)
			require.Equal(t, tc.trial, opts.TrialRetrieval4)
			return nil
		})
		require.Equal(t, tc.code, code, tc.args)
		require.Equal(t, tc.code == 0, called)
	}
	_, _, _, err := parseFrameworkLawReleaseArgs([]string{flag}, false)
	require.Error(t, err)
	_, _, _, err = parseFrameworkDraftLinksArgs([]string{"drafts.yaml", flag})
	require.Error(t, err)
}

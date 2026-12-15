package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"github.com/stretchr/testify/require"
)

func TestFrameworksBuild_LawReleaseFlagRepeatableAndReachesOptions(t *testing.T) {
	rel, raw, trial, err := parseFrameworkBuildFlags([]string{
		"20990101",
		"--law-release", "vn/20990101=/tmp/law-vn",
		"--law-release=la/20990102=/tmp/law-la",
	})
	require.NoError(t, err)
	require.Equal(t, "20990101", rel)
	require.Equal(t, []string{"vn/20990101=/tmp/law-vn", "la/20990102=/tmp/law-la"}, raw)

	require.False(t, trial)

	var gotRel string
	var gotOpts build.RunOptions
	calls := 0
	var out, errout bytes.Buffer
	code := runFrameworksBuildWith(context.Background(), []string{
		"20990101",
		"--law-release=vn/20990101=/tmp/law-vn",
	}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, r string, opts build.RunOptions) error {
		calls++
		gotRel = r
		gotOpts = opts
		return nil
	})
	require.Equal(t, 0, code, errout.String())
	require.Equal(t, 1, calls)
	require.Equal(t, "20990101", gotRel)
	require.Equal(t, []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}}, gotOpts.LawReleases)
}

func TestFrameworksBuild_InvalidReleaseUsage(t *testing.T) {
	for _, rel := range []string{"--help", "-h", "--unknown-flag", "", "2026"} {
		t.Run(rel, func(t *testing.T) {
			var out, errout bytes.Buffer
			calls := 0
			code := runFrameworksBuildWith(context.Background(), []string{rel}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(context.Context, string, build.RunOptions) error {
				calls++
				return nil
			})
			require.Equal(t, 2, code)
			require.Zero(t, calls)
			require.Empty(t, out.String())
			require.Equal(t, frameworksUsage+"\n", errout.String())

			out.Reset()
			errout.Reset()
			code = Run(context.Background(), []string{"frameworks", "build", rel}, &out, &errout)
			require.Equal(t, 2, code)
			require.Empty(t, out.String())
			require.Equal(t, frameworksUsage+"\n", errout.String())
		})
	}
}

func TestFrameworksBuild_MalformedLawReleaseRefusedBeforeWork(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing equals", []string{"20990101", "--law-release", "vn/20990101"}},
		{"missing slash", []string{"20990101", "--law-release", "vn=/tmp/law-vn"}},
		{"unsupported country", []string{"20990101", "--law-release", "la/20990101=/tmp/law-la"}},
		{"relative dir", []string{"20990101", "--law-release", "vn/20990101=relative/dir"}},
		{"duplicate country", []string{"20990101", "--law-release", "vn/20990101=/tmp/a", "--law-release", "vn/20990102=/tmp/b"}},
		{"missing flag value", []string{"20990101", "--law-release"}},
		{"unknown flag", []string{"20990101", "--unknown", "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var out, errout bytes.Buffer
			code := runFrameworksBuildWith(context.Background(), tc.args, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(context.Context, string, build.RunOptions) error {
				calls++
				return nil
			})
			require.Equal(t, 2, code)
			require.Zero(t, calls)
		})
	}

	root := t.TempDir()
	t.Chdir(root)
	work := filepath.Join(root, "work")
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(root, "source"))
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	var out, errout bytes.Buffer
	code := Run(context.Background(), []string{"frameworks", "build", "20990101", "--law-release", "bad"}, &out, &errout)
	require.Equal(t, 2, code)
	_, statErr := os.Stat(work)
	require.True(t, os.IsNotExist(statErr))
}

func TestFrameworksBuild_TrialOptIn(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		code  int
		trial bool
	}{
		{[]string{"20990101"}, 0, false},
		{[]string{"20990101", "--trial-retrieval-3"}, 0, true},
		{[]string{"--trial-retrieval-3", "20990101", "--law-release", "vn/20990101=/invented"}, 0, true},
		{[]string{"20990101", "--trial-retrieval-3", "--trial-retrieval-3"}, 2, false},
		{[]string{"20990101", "--trial-retrieval-3=false"}, 2, false},
	} {
		called := false
		code := runFrameworksBuildWith(t.Context(), tc.args, io.Discard, io.Discard, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, _ string, opts build.RunOptions) error {
			called = true
			require.Equal(t, tc.trial, opts.TrialRetrieval3)
			return nil
		})
		require.Equal(t, tc.code, code, tc.args)
		require.Equal(t, tc.code == 0, called)
	}
	_, _, _, err := parseFrameworkLawReleaseArgs([]string{"--trial-retrieval-3"}, false)
	require.Error(t, err)
}

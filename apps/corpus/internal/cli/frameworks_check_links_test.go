package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"github.com/stretchr/testify/require"
)

func TestFrameworksCheckLinks_FlagsAndExitCodes(t *testing.T) {
	t.Run("both flag spellings parsed by shared parser", func(t *testing.T) {
		var gotOpts build.RunOptions
		calls := 0
		var out, errout bytes.Buffer
		code := runFrameworksCheckLinksWith(context.Background(), []string{
			"--law-release", "vn/20990101=/tmp/law-vn",
		}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, w io.Writer, opts build.RunOptions) error {
			calls++
			gotOpts = opts
			_, err := io.WriteString(w, "{\"law_releases\":[],\"records\":[]}\n")
			return err
		})
		require.Equal(t, 0, code, errout.String())
		require.Equal(t, 1, calls)
		require.Equal(t, []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}}, gotOpts.LawReleases)
		require.Equal(t, "{\"law_releases\":[],\"records\":[]}\n", out.String())
		require.Empty(t, errout.String())

		out.Reset()
		errout.Reset()
		calls = 0
		gotOpts = build.RunOptions{}
		code = runFrameworksCheckLinksWith(context.Background(), []string{
			"--law-release=vn/20990102=/tmp/law-vn-2",
		}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, w io.Writer, opts build.RunOptions) error {
			calls++
			gotOpts = opts
			_, err := io.WriteString(w, "{\"law_releases\":[],\"records\":[]}\n")
			return err
		})
		require.Equal(t, 0, code, errout.String())
		require.Equal(t, 1, calls)
		require.Equal(t, []lawinput.Selection{{Country: "vn", Rel: "20990102", Dir: "/tmp/law-vn-2"}}, gotOpts.LawReleases)
	})

	t.Run("stale returns exit 1 with report on stdout and empty stderr", func(t *testing.T) {
		var out, errout bytes.Buffer
		code := runFrameworksCheckLinksWith(context.Background(), nil, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, w io.Writer, _ build.RunOptions) error {
			_, _ = io.WriteString(w, "{\"law_releases\":[],\"records\":[{\"id\":\"l1\",\"kind\":\"control_law_link\",\"target_key\":\"vn:vbpl:1\",\"outcome\":\"stale\",\"reason\":\"1\"}]}\n")
			return build.ErrLinksStale
		})
		require.Equal(t, 1, code)
		require.Contains(t, out.String(), `"outcome":"stale"`)
		require.Empty(t, errout.String())
	})

	t.Run("validation error returns exit 1 with static message on stderr", func(t *testing.T) {
		var out, errout bytes.Buffer
		code := runFrameworksCheckLinksWith(context.Background(), nil, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(context.Context, io.Writer, build.RunOptions) error {
			return errors.New("validate control-law links: *errors.errorString")
		})
		require.Equal(t, 1, code)
		require.Empty(t, out.String())
		require.Equal(t, "validate control-law links: *errors.errorString\n", errout.String())
	})
}

func TestFrameworksCheckLinks_UsageAndMalformedFlags(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		wantFlagErr string
		wantStderr  string
	}{
		{"positional argument", []string{"20990101"}, `unexpected argument "20990101"`, frameworksUsage},
		{"unknown flag", []string{"--unknown", "x"}, `unknown flag "--unknown"`, frameworksUsage},
		{"missing flag value", []string{"--law-release"}, "missing value for --law-release", frameworksUsage},
		{"missing equals", []string{"--law-release", "vn/20990101"}, "", "invalid law release selection: missing '='"},
		{"missing slash", []string{"--law-release", "vn=/tmp/law-vn"}, "", "invalid law release selection: missing '/'"},
		{"duplicate country", []string{"--law-release", "vn/20990101=/tmp/a", "--law-release=vn/20990102=/tmp/b"}, "", `duplicate law release selection for country "vn"`},
		{"unsupported country", []string{"--law-release=la/20990101=/tmp/la"}, "", `unsupported law release country "la"`},
		{"relative dir", []string{"--law-release=vn/20990101=relative/dir"}, "", "law release directory must be a clean absolute path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantFlagErr != "" {
				_, _, flagErr := parseFrameworkLawReleaseFlags(tc.args, false)
				require.ErrorContains(t, flagErr, tc.wantFlagErr)
			}
			calls := 0
			var out, errout bytes.Buffer
			code := runFrameworksCheckLinksWith(context.Background(), tc.args, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(context.Context, io.Writer, build.RunOptions) error {
				calls++
				return nil
			})
			require.Equal(t, 2, code)
			require.Zero(t, calls)
			require.Empty(t, out.String())
			require.Contains(t, errout.String(), tc.wantStderr)
		})
	}

	root := t.TempDir()
	t.Chdir(root)
	work := filepath.Join(root, "work")
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(root, "source"))
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	var out, errout bytes.Buffer
	code := Run(context.Background(), []string{"frameworks", "check-links", "extra"}, &out, &errout)
	require.Equal(t, 2, code)
	require.Equal(t, frameworksUsage+"\n", errout.String())
	_, statErr := os.Stat(work)
	require.True(t, os.IsNotExist(statErr))
}

func TestFrameworksCheckLinks_DoesNotConstructEmbedderOrDatabase(t *testing.T) {
	embedderCalls := 0
	databaseCalls := 0
	checkCalls := 0
	deps := frameworkBuildDeps{
		table: parse.Default(),
		newEmbedder: func() build.Embedder {
			embedderCalls++
			t.Fatal("embedder constructor must not be called")
			return nil
		},
		newDatabase: func() build.Database {
			databaseCalls++
			t.Fatal("database constructor must not be called")
			return nil
		},
		runBuild: func(context.Context, string, io.Writer, build.Embedder, build.Database, build.RunOptions, ...build.CalibrationOpener) error {
			t.Fatal("build runner must not be called")
			return nil
		},
		checkLinks: func(_ context.Context, w io.Writer, _ build.RunOptions) error {
			checkCalls++
			_, err := io.WriteString(w, "{\"law_releases\":[],\"records\":[]}\n")
			return err
		},
	}

	var out, errout bytes.Buffer
	code := runFrameworksWithDeps(context.Background(), []string{"check-links"}, &out, &errout, deps)
	require.Equal(t, 0, code, errout.String())
	require.Equal(t, 1, checkCalls)
	require.Zero(t, embedderCalls)
	require.Zero(t, databaseCalls)
	require.Equal(t, "{\"law_releases\":[],\"records\":[]}\n", out.String())

	root := t.TempDir()
	t.Chdir(root)
	home := filepath.Join(root, "home")
	source := filepath.Join(root, "source")
	work := filepath.Join(root, "work")
	require.NoError(t, os.MkdirAll(home, 0700))
	require.NoError(t, os.MkdirAll(source, 0700))
	require.NoError(t, os.MkdirAll("sources", 0700))
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	t.Setenv("CORPUS_EMBEDDER_URL", "://invalid-url")
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", "://invalid-url")
	data := []byte(`{"catalog":{"groups":[{"id":"aa","title":"invented"}]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(source, "catalog.json"), data, 0600))
	reg := fmt.Sprintf("frameworks:\n  - code: fw-alpha\n    version: v1\n    name: Invented\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: cc0\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 1\n    files:\n      - path: catalog.json\n        sha256: %x\n        size: %d\n        role: catalog\n        format: json\n", sha256.Sum256(data), len(data)) //nolint:misspell // Match registry field names.
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(reg), 0600))

	out.Reset()
	errout.Reset()
	code = Run(context.Background(), []string{"frameworks", "check-links"}, &out, &errout)
	require.Equal(t, 0, code, errout.String())
	require.Equal(t, "{\"law_releases\":[],\"records\":[]}\n", out.String())
	require.Empty(t, errout.String())
	entries, err := os.ReadDir(work)
	require.NoError(t, err)
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	require.Equal(t, []string{"tmp"}, names)
}

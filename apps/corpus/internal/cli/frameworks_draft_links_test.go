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

func TestFrameworksDraftLinks_FlagsAndExitCodes(t *testing.T) {
	t.Run("both flag spellings parsed by shared parser", func(t *testing.T) {
		var gotPath string
		var gotOpts build.RunOptions
		calls := 0
		var out, errout bytes.Buffer
		code := runFrameworksDraftLinksWith(context.Background(), []string{
			"--law-release", "vn/20990101=/tmp/law-vn", "/tmp/drafts.yaml",
		}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, path string, w, _ io.Writer, opts build.RunOptions) error {
			calls++
			gotPath = path
			gotOpts = opts
			_, err := io.WriteString(w, "- id: \"link-1\"\n")
			return err
		})
		require.Equal(t, 0, code, errout.String())
		require.Equal(t, 1, calls)
		require.Equal(t, "/tmp/drafts.yaml", gotPath)
		require.Equal(t, []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}}, gotOpts.LawReleases)
		require.Equal(t, "- id: \"link-1\"\n", out.String())
		require.Empty(t, errout.String())

		out.Reset()
		errout.Reset()
		calls = 0
		gotPath = ""
		gotOpts = build.RunOptions{}
		code = runFrameworksDraftLinksWith(context.Background(), []string{
			"/tmp/drafts-2.yaml", "--law-release=vn/20990102=/tmp/law-vn-2",
		}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, path string, w, _ io.Writer, opts build.RunOptions) error {
			calls++
			gotPath = path
			gotOpts = opts
			_, err := io.WriteString(w, "- id: \"link-2\"\n")
			return err
		})
		require.Equal(t, 0, code, errout.String())
		require.Equal(t, 1, calls)
		require.Equal(t, "/tmp/drafts-2.yaml", gotPath)
		require.Equal(t, []lawinput.Selection{{Country: "vn", Rel: "20990102", Dir: "/tmp/law-vn-2"}}, gotOpts.LawReleases)
	})

	t.Run("draft validation failure returns exit 1 with per-draft stderr and empty stdout", func(t *testing.T) {
		var out, errout bytes.Buffer
		code := runFrameworksDraftLinksWith(context.Background(), []string{"/tmp/drafts.yaml"}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(_ context.Context, _ string, _, ew io.Writer, _ build.RunOptions) error {
			_, _ = io.WriteString(ew, "draft-1: stale reason 1\n")
			return build.ErrDraftLinksFailed
		})
		require.Equal(t, 1, code)
		require.Empty(t, out.String())
		require.Equal(t, "draft-1: stale reason 1\n", errout.String())
	})

	t.Run("unexpected error returns exit 1 with error message on stderr", func(t *testing.T) {
		var out, errout bytes.Buffer
		code := runFrameworksDraftLinksWith(context.Background(), []string{"/tmp/drafts.yaml"}, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(context.Context, string, io.Writer, io.Writer, build.RunOptions) error {
			return errors.New("missing law release selection for country vn")
		})
		require.Equal(t, 1, code)
		require.Empty(t, out.String())
		require.Equal(t, "missing law release selection for country vn\n", errout.String())
	})
}

func TestFrameworksDraftLinks_UsageAndMalformedFlags(t *testing.T) {
	require.Contains(t, frameworksUsage, "draft-links")

	for _, tc := range []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"missing drafts file", nil, frameworksUsage},
		{"extra positional argument", []string{"a.yaml", "b.yaml"}, frameworksUsage},
		{"unknown flag", []string{"--unknown", "x", "a.yaml"}, frameworksUsage},
		{"missing flag value", []string{"a.yaml", "--law-release"}, frameworksUsage},
		{"missing equals", []string{"--law-release", "vn/20990101", "a.yaml"}, "invalid law release selection: missing '='"},
		{"missing slash", []string{"--law-release", "vn=/tmp/law-vn", "a.yaml"}, "invalid law release selection: missing '/'"},
		{"duplicate country", []string{"--law-release", "vn/20990101=/tmp/a", "--law-release=vn/20990102=/tmp/b", "a.yaml"}, `duplicate law release selection for country "vn"`},
		{"unsupported country", []string{"--law-release=la/20990101=/tmp/la", "a.yaml"}, `unsupported law release country "la"`},
		{"relative dir", []string{"--law-release=vn/20990101=relative/dir", "a.yaml"}, "law release directory must be a clean absolute path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var out, errout bytes.Buffer
			code := runFrameworksDraftLinksWith(context.Background(), tc.args, &out, &errout, newFrameworkBuildOptions(nil, parse.Default()), func(context.Context, string, io.Writer, io.Writer, build.RunOptions) error {
				calls++
				return nil
			})
			require.Equal(t, 2, code)
			require.Zero(t, calls)
			require.Empty(t, out.String())
			require.Contains(t, errout.String(), tc.wantStderr)
		})
	}
}

func TestFrameworksDraftLinks_DoesNotConstructEmbedderOrDatabase(t *testing.T) {
	draftsFile := filepath.Join(t.TempDir(), "non-empty-drafts.yaml")
	require.NoError(t, os.WriteFile(draftsFile, []byte("- id: \"link-1\"\n  kind: \"control_law_link\"\n"), 0600))
	draftCalls := 0
	var gotOpts build.RunOptions
	deps := frameworkBuildDeps{
		table: parse.Default(),
		newEmbedder: func() build.Embedder {
			t.Fatal("embedder constructor must not be called")
			return nil
		},
		newDatabase: func() build.Database {
			t.Fatal("database constructor must not be called")
			return nil
		},
		runBuild: func(context.Context, string, io.Writer, build.Embedder, build.Database, build.RunOptions, ...build.CalibrationOpener) error {
			t.Fatal("build runner must not be called")
			return nil
		},
		draftLinks: func(_ context.Context, path string, w, _ io.Writer, opts build.RunOptions) error {
			draftCalls++
			require.Equal(t, draftsFile, path)
			gotOpts = opts
			_, err := io.WriteString(w, "- id: \"link-1\"\n")
			return err
		},
	}

	var out, errout bytes.Buffer
	code := runFrameworksWithDeps(context.Background(), []string{"draft-links", "--law-release", "vn/20990101=/tmp/law-vn", draftsFile}, &out, &errout, deps)
	require.Equal(t, 0, code, errout.String())
	require.Equal(t, 1, draftCalls)
	require.Equal(t, []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}}, gotOpts.LawReleases)
	require.Equal(t, "- id: \"link-1\"\n", out.String())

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
	draftsPath := filepath.Join(root, "drafts.yaml")
	draftYAML := "- id: \"link-cli-1\"\n  kind: \"control_law_link\"\n  target: { key: \"vn:vbpl:1\", anchor: \"dieu-5\" }\n  claim: { control: { code: \"fw-alpha\", version: \"v1\", citation: \"A\" }, relation_kind: \"related\" }\n  evidence: { quote: \"synthetic cli staging quote text\" }\n  reviewed: { date: \"2099-11-18\", by: \"owner\", method: \"human\" }\n"
	require.NoError(t, os.WriteFile(draftsPath, []byte(draftYAML), 0600))

	out.Reset()
	errout.Reset()
	missingLawDir := filepath.Join(root, "missing-law-release")
	code = Run(context.Background(), []string{"frameworks", "draft-links", "--law-release", "vn/20990101=" + missingLawDir, draftsPath}, &out, &errout)
	require.Equal(t, 1, code)
	require.Empty(t, out.String())
	require.Contains(t, errout.String(), "verify law release vn")
	require.NotContains(t, errout.String(), "embedder")
	require.NotContains(t, errout.String(), "database")
	entries, err := os.ReadDir(work)
	require.NoError(t, err)
	for _, entry := range entries {
		require.False(t, entry.IsDir() && entry.Name() != "tmp" && entry.Name() != "diagnostics", "unexpected scratch entry %s", entry.Name())
	}
}

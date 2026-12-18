package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	frameworkexport "danny.vn/trachuan/internal/frameworks/export"
	"github.com/stretchr/testify/require"
)

func TestFrameworksExport_FlagsAndDispatch(t *testing.T) {
	t.Run("parses positional rel and both flag spellings", func(t *testing.T) {
		t.Setenv("FRAMEWORKS_WORK_DIR", "/wrong/env/work")
		t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
		t.Setenv("CORPUS_BUILDER_DATABASE_URL", "://invalid-url")

		for _, args := range [][]string{
			{"20990101", "--signed-release", "/tmp/signed", "--out", "/tmp/out"},
			{"--signed-release=/tmp/signed", "20990101", "--out=/tmp/out"},
		} {
			var gotReq frameworkexport.Request
			calls := 0
			var out, errout bytes.Buffer
			code := runFrameworksExportWith(context.Background(), args, &errout, build.Config{WorkDir: "/tmp/work"}, nil, func(_ context.Context, req frameworkexport.Request) error {
				calls++
				gotReq = req
				return nil
			})
			require.Equal(t, 0, code, errout.String())
			require.Equal(t, 1, calls)
			require.Empty(t, out.String())
			require.Empty(t, errout.String())
			require.Equal(t, frameworkexport.Request{
				Rel:              "20990101",
				WorkDir:          "/tmp/work",
				SignedReleaseDir: "/tmp/signed",
				OutDir:           "/tmp/out",
			}, gotReq)
		}
	})

	t.Run("export error returns exit 1 with error on stderr", func(t *testing.T) {
		var errout bytes.Buffer
		code := runFrameworksExportWith(context.Background(), []string{
			"20990101", "--signed-release", "/tmp/signed", "--out", "/tmp/out",
		}, &errout, build.Config{WorkDir: "/tmp/work"}, nil, func(context.Context, frameworkexport.Request) error {
			return errors.New("identity digest mismatch")
		})
		require.Equal(t, 1, code)
		require.Equal(t, "identity digest mismatch\n", errout.String())
	})

	t.Run("does not construct embedder or database or fall through to edges command", func(t *testing.T) {
		t.Setenv("FRAMEWORKS_WORK_DIR", "/tmp/work")
		calls := 0
		var gotReq frameworkexport.Request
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
			runExport: func(_ context.Context, req frameworkexport.Request) error {
				calls++
				gotReq = req
				return nil
			},
		}

		var out, errout bytes.Buffer
		code := runFrameworksWithDeps(context.Background(), []string{
			"export", "20990102", "--signed-release", "/tmp/signed", "--out", "/tmp/out",
		}, &out, &errout, deps)
		require.Equal(t, 0, code, errout.String())
		require.Equal(t, 1, calls)
		require.Equal(t, "20990102", gotReq.Rel)
		require.Empty(t, out.String())
		require.Empty(t, errout.String())

		out.Reset()
		errout.Reset()
		code = runFrameworksWithDeps(context.Background(), []string{"export", "20990102"}, &out, &errout, deps)
		require.Equal(t, 2, code)
		require.Contains(t, errout.String(), "export <rel> --signed-release <dir> --out <dir>")
		require.Equal(t, 1, calls)
	})
}

func TestFrameworksExport_UsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no args", nil},
		{"missing signed-release", []string{"20990101", "--out", "/tmp/out"}},
		{"missing out", []string{"20990101", "--signed-release", "/tmp/signed"}},
		{"missing rel", []string{"--signed-release", "/tmp/signed", "--out", "/tmp/out"}},
		{"missing signed-release value", []string{"20990101", "--out", "/tmp/out", "--signed-release"}},
		{"missing out value", []string{"20990101", "--signed-release", "/tmp/signed", "--out"}},
		{"empty signed-release value", []string{"20990101", "--signed-release=", "--out=/tmp/out"}},
		{"empty out value", []string{"20990101", "--signed-release=/tmp/signed", "--out="}},
		{"duplicate signed-release", []string{"20990101", "--signed-release", "/tmp/a", "--signed-release", "/tmp/b", "--out", "/tmp/out"}},
		{"duplicate signed-release equals form", []string{"20990101", "--signed-release=/tmp/a", "--signed-release=/tmp/b", "--out=/tmp/out"}},
		{"duplicate out", []string{"20990101", "--signed-release", "/tmp/a", "--out", "/tmp/b", "--out", "/tmp/c"}},
		{"duplicate out equals form", []string{"20990101", "--signed-release=/tmp/a", "--out=/tmp/b", "--out=/tmp/c"}},
		{"unknown flag", []string{"20990101", "--signed-release", "/tmp/a", "--out", "/tmp/b", "--extra", "x"}},
		{"unknown flag before rel", []string{"--extra", "20990101", "--signed-release", "/tmp/a", "--out", "/tmp/b"}},
		{"unknown flag first with no rel", []string{"--help", "--signed-release", "/tmp/a", "--out", "/tmp/b"}},
		{"extra positional arg", []string{"20990101", "20990102", "--signed-release", "/tmp/a", "--out", "/tmp/b"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var errout bytes.Buffer
			code := runFrameworksExportWith(context.Background(), tc.args, &errout, build.Config{WorkDir: "/tmp/work"}, nil, func(context.Context, frameworkexport.Request) error {
				calls++
				return nil
			})
			require.Equal(t, 2, code)
			require.Zero(t, calls)
			require.Equal(t, frameworksExportUsage+"\n", errout.String())
		})
	}

	t.Run("unknown flag first with no rel hits flag branch", func(t *testing.T) {
		_, _, _, err := parseFrameworkExportArgs([]string{"--help", "--signed-release", "/tmp/a", "--out", "/tmp/b"})
		require.EqualError(t, err, "unknown flag")
	})

	t.Run("invalid rel exits 2", func(t *testing.T) {
		calls := 0
		var errout bytes.Buffer
		code := runFrameworksExportWith(context.Background(), []string{
			"20990230", "--signed-release", "/tmp/a", "--out", "/tmp/b",
		}, &errout, build.Config{WorkDir: "/tmp/work"}, nil, func(context.Context, frameworkexport.Request) error {
			calls++
			return nil
		})
		require.Equal(t, 2, code)
		require.Zero(t, calls)
		require.Equal(t, "invalid frameworks release\n", errout.String())
	})

	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	var out, errout bytes.Buffer
	code := Run(context.Background(), []string{"frameworks", "export", "20990101", "--signed-release", "/tmp/s", "--out", filepath.Join(root, "out")}, &out, &errout)
	require.Equal(t, 1, code)
	require.Contains(t, errout.String(), "FRAMEWORKS_WORK_DIR is required")
	_, statErr := os.Lstat(filepath.Join(root, "out"))
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestFrameworksExport_ConfigErrorIsReportedWithoutRunning(t *testing.T) {
	cause := errors.New("resolve working directory")
	calls := 0
	var errout bytes.Buffer
	code := runFrameworksExportWith(context.Background(), []string{"20990101", "--signed-release", "/tmp/a", "--out", "/tmp/b"}, &errout, build.Config{}, cause, func(context.Context, frameworkexport.Request) error {
		calls++
		return nil
	})
	require.Equal(t, 1, code)
	require.Zero(t, calls)
	require.Equal(t, cause.Error()+"\n", errout.String())
}

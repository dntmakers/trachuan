package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func localCommandDouble(t *testing.T, work string, calls *[][]string) frameworkBuildDeps {
	t.Helper()
	deps := defaultFrameworkBuildDeps(parse.Default())
	deps.config, deps.configErr = build.Config{WorkDir: work, RegistryPath: filepath.Join(work, "absent.yaml")}, nil
	deps.runLocal = func(_ context.Context, _ build.Config, args []string, _ io.Writer, _ build.PDFExtractor, _ parse.Table, _ build.LocalOCRGate) error {
		*calls = append(*calls, args)
		return nil
	}
	return deps
}

func TestFrameworksUsage_MalformedCallsTouchNothing(t *testing.T) {
	cases := [][]string{nil, {"embed", "1"}, {"fw-alpha", "--help"}}
	for _, word := range []string{"--help", "-h", ""} {
		cases = append(cases, []string{word}, []string{word, "extra"}, []string{word, "1"}, []string{word, "1", "extra"})
	}
	cases = append(cases, []string{"unknown"}, []string{"unknown", "1", "extra"})
	for _, args := range cases {
		t.Run(fmt.Sprintf("%q", args), func(t *testing.T) {
			var out, errout bytes.Buffer
			status := runFrameworksGuarded(context.Background(), args, &out, &errout, func() frameworkBuildDeps {
				t.Fatal("configuration loaded")
				return frameworkBuildDeps{}
			})
			require.Equal(t, 2, status)
			require.Empty(t, out.String())
			require.Equal(t, frameworksUsage+"\n", errout.String())
		})
	}
}

func TestFrameworksUsage_MalformedCommandsRunNoLocalCommand(t *testing.T) {
	for _, args := range [][]string{{"edges", "1"}, {"check-titles", "1"}, {"import-titles", "x"}, {"release-row", "a", "b"}} {
		t.Run(fmt.Sprintf("%q", args), func(t *testing.T) {
			var calls [][]string
			var out, errout bytes.Buffer
			status := runFrameworksWithDeps(context.Background(), args, &out, &errout, localCommandDouble(t, t.TempDir(), &calls))
			require.Equal(t, 2, status)
			require.Empty(t, calls)
			require.Empty(t, out.String())
			require.Equal(t, frameworksUsage+"\n", errout.String())
		})
	}
}

func TestFrameworksUsage_LocalCommandsStillRun(t *testing.T) {
	file, err := os.Open("../../../../sources/frameworks.yaml")
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	reg, err := registry.ParseForCapture(file, parse.Default())
	require.NoError(t, err)
	require.NotEmpty(t, reg.Frameworks)
	cases := [][]string{{"edges"}, {"fw-alpha", "v1"}, {"unknown", "extra"}, {"unknown", "1"}}
	for _, v := range reg.Frameworks {
		cases = append(cases, []string{v.Code, v.Version})
	}
	for _, args := range cases {
		var calls [][]string
		var out, errout bytes.Buffer
		status := runFrameworksWithDeps(context.Background(), args, &out, &errout, localCommandDouble(t, t.TempDir(), &calls))
		require.Zero(t, status, "%q %s", args, errout.String())
		require.Equal(t, [][]string{args}, calls)
	}
}

func TestFrameworksUsage_UnknownEditionFailsInRegistry(t *testing.T) {
	path, err := filepath.Abs("../../../../sources/frameworks.yaml")
	require.NoError(t, err)
	deps := defaultFrameworkBuildDeps(parse.Default())
	deps.config, deps.configErr = build.Config{RegistryPath: path}, nil
	var out, errout bytes.Buffer
	status := runFrameworksWithDeps(context.Background(), []string{"unknown", "extra"}, &out, &errout, deps)
	require.Equal(t, 1, status)
	require.Empty(t, out.String())
	require.Equal(t, "frameworks command failed\n", errout.String())
}

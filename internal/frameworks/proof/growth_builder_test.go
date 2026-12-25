//go:build frameworksproof

package proof

import (
	"bytes"
	"errors"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func TestGrowthBuildConfig_CopiesOnlyToolPathsAndErrors(t *testing.T) {
	dumpErr, restoreErr, infoErr, ppmErr := errors.New("dump"), errors.New("restore"), errors.New("info"), errors.New("ppm")
	tools := build.Config{
		SourceDir: "/caller/source", WorkDir: "/caller/work", RegistryPath: "/caller/registry", FloorsPath: "/caller/floors", TempDir: "/caller/tmp",
		BuilderDatabaseURL: "postgres://invented", BuilderDatabaseErr: errors.New("builder"), BuilderTemplate: "invented_template",
		PgDumpPath: "/bin/pg_dump", PgDumpErr: dumpErr, PgRestorePath: "/bin/pg_restore", PgRestoreErr: restoreErr,
		PDFInfoPath: "/bin/pdfinfo", PDFInfoErr: infoErr, PDFToPPMPath: "/bin/pdftoppm", PDFToPPMErr: ppmErr,
		EmbedderURL: "http://invented-embedder", QueryEmbedderURL: "http://invented-query",
	}
	got := growthBuildConfig("/stage", GrowthBuildConfig{Tools: tools}, "/stage/source", "/stage/work")
	require.Equal(t, build.Config{
		SourceDir: "/stage/source", WorkDir: "/stage/work", RegistryPath: "/stage/sources/frameworks.yaml",
		FloorsPath: "/stage/sources/frameworks-floors.yaml", TempDir: "/stage/work/tmp",
		PgDumpPath: "/bin/pg_dump", PgDumpErr: dumpErr, PgRestorePath: "/bin/pg_restore", PgRestoreErr: restoreErr,
		PDFInfoPath: "/bin/pdfinfo", PDFInfoErr: infoErr, PDFToPPMPath: "/bin/pdftoppm", PDFToPPMErr: ppmErr,
	}, got)
}

func TestRequireGrowthRetrievalGroups(t *testing.T) {
	families := func(linux, kubernetes int) [][2]string {
		out := [][2]string{{"fw-free-a", "fw-free-a"}}
		for i := range linux {
			out = append(out, [2]string{"cisbenchubuntu-" + string(rune('a'+i)), "cis:linux"})
		}
		for i := range kubernetes {
			out = append(out, [2]string{"cisbenchgke-" + string(rune('a'+i)), "cis:kubernetes"})
		}
		return out
	}
	require.NoError(t, requireGrowthRetrievalGroups(families(9, 9)))
	require.ErrorIs(t, requireGrowthRetrievalGroups(families(8, 9)), errGrowthRetrievalGroups)
	require.ErrorIs(t, requireGrowthRetrievalGroups(families(9, 8)), errGrowthRetrievalGroups)
	require.ErrorIs(t, requireGrowthRetrievalGroups(families(9, 0)), errGrowthRetrievalGroups)
	require.ErrorIs(t, requireGrowthRetrievalGroups(families(0, 0)), errGrowthRetrievalGroups)
	extra := append(families(9, 9), [2]string{"other-a", "other"}, [2]string{"other-b", "other"})
	require.ErrorIs(t, requireGrowthRetrievalGroups(extra), errGrowthRetrievalGroups)
}

func TestGrowthFixture_UngroupedStemsFailTheGroupRequirement(t *testing.T) {
	fixture, raw, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	for _, prefix := range fixture.Prefixes() {
		families, famErr := fixture.ExpectedFamilies(prefix.Name)
		require.NoError(t, famErr)
		require.NoError(t, requireGrowthRetrievalGroups(families), prefix.Name)
	}
	variant, err := DecodeGrowthFixture(bytes.ReplaceAll(raw, []byte("cisbench"), []byte("cisbnch")), GrowthEmbedderSynthetic)
	require.NoError(t, err)
	families, err := variant.ExpectedFamilies("base")
	require.NoError(t, err)
	require.ErrorIs(t, requireGrowthRetrievalGroups(families), errGrowthRetrievalGroups)
}

//go:build integration

package releasecheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const frameworksDumpScript = `import sys
sys.path.insert(0,sys.argv[1])
from frameworks_dump import check_dump
try:
    check_dump(sys.argv[2], int(sys.argv[3]))
    print('ok')
except ValueError as error:
    print(error)
`

func frameworksDumpCheck(t *testing.T, restorePath, dump string, version int) string {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", frameworksDumpScript, filepath.Join(root, "deploy/github"), dump, strconv.Itoa(version))
	cmd.Env = append(os.Environ(), "CORPUS_PG_RESTORE="+restorePath)
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("run signer dump check: %v", err)
	}
	return strings.TrimSpace(string(output))
}

func TestFrameworksDump_SignerReadsTheSchemaFromTheArchive(t *testing.T) {
	dumpPath, restorePath, _ := frameworksClients(t)
	const differs = "frameworks dump schema differs from release schema version"
	for _, tc := range []struct {
		name       string
		tables     int
		textSource string
		change     string
		one, two   string
	}{
		{"schema 1", 1, "ocr", "", "ok", differs},
		{"schema 2", 2, "ocr_agent_corrected", "", differs, "ok"},
		{"schema 1 tables labeled 2", 1, "ocr", relabelFrameworksRelease(2), differs, differs},
		{"schema 2 tables labeled 1", 2, "ocr_agent_corrected", relabelFrameworksRelease(1), differs, differs},
		{"unvalidated schema 1 text source", 1, "ocr", `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr')) NOT VALID`, differs, differs},
		{"case-insensitive schema 1 text source", 1, "ocr", `CREATE COLLATION invented_ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
 ALTER TABLE source_file ALTER COLUMN text_source TYPE text COLLATE invented_ci`, differs, differs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, _, _ := frameworkSmokeFixtureVersion(t, tc.tables, tc.textSource)
			if tc.change != "" {
				if _, err := source.Exec(t.Context(), tc.change); err != nil {
					t.Fatal(err)
				}
			}
			config := source.Config().ConnConfig
			dump := filepath.Join(t.TempDir(), "frameworks.dump")
			pgCommand(t, config, dumpPath, nil, "-Fc", "-Z", "zstd:1", "--no-owner", "--no-privileges", "--no-comments", "--file", dump, config.Database)
			for version, want := range map[int]string{1: tc.one, 2: tc.two} {
				if got := frameworksDumpCheck(t, restorePath, dump, version); got != want {
					t.Fatalf("dump of %s checked as schema %d: got %q, want %q", tc.name, version, got, want)
				}
			}
		})
	}
}

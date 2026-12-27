//go:build integration

package releasecheck

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const frameworksDumpScript = `import sys
sys.path.insert(0,sys.argv[1])
from decimal import Decimal
from frameworks_dump import check_dump
from frameworks_recipes import parse
try:
    check_dump(sys.argv[2], int(sys.argv[3]), parse(sys.stdin.buffer.read(), parse_float=Decimal))
    print('ok')
except ValueError as error:
    print(error)
`

func frameworksDumpCheck(t *testing.T, restorePath, dump string, version int, retrieval []byte) string {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", frameworksDumpScript, filepath.Join(root, "deploy/github"), dump, strconv.Itoa(version))
	cmd.Stdin = bytes.NewReader(retrieval)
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
	const unsupported = "unsupported frameworks schema version"
	for _, tc := range []struct {
		name       string
		schema     int
		textSource string
		change     string
		want       string
	}{
		{"schema 2", 2, "ocr_agent_corrected", "", "ok"},
		{"schema 3", 3, "ocr_agent_corrected", "", "ok"},
		{"schema 3 tables labeled 2", 3, "ocr_agent_corrected", relabelFrameworksRelease(2), differs},
		{"missing schema 3 block column", 3, "ocr", `ALTER TABLE control_text DROP COLUMN body_blocks`, differs},
		{"missing schema 3 block check", 3, "ocr", `ALTER TABLE control_text DROP CONSTRAINT control_text_body_blocks_check`, differs},
		{"schema 2 tables labeled 1", 2, "ocr_agent_corrected", relabelFrameworksRelease(1), differs},
		{"unvalidated schema 2 text source", 2, "ocr", `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected')) NOT VALID`, differs},
		{"case-insensitive schema 2 text source", 2, "ocr", `CREATE COLLATION invented_ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
 ALTER TABLE source_file ALTER COLUMN text_source TYPE text COLLATE invented_ci`, differs},
		{"missing schema 2 evidence provenance", 2, "ocr", `ALTER TABLE mapping_evidence DROP COLUMN text_source`, differs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, _, _ := frameworkSmokeFixtureVersion(t, tc.schema, tc.textSource)
			if tc.schema == 3 {
				useSchemaThreeSteps(t, source)
			}
			if tc.change != "" {
				if _, err := source.Exec(t.Context(), tc.change); err != nil {
					t.Fatal(err)
				}
			}
			var retrieval []byte
			if err := source.QueryRow(t.Context(), `SELECT retrieval_recipe FROM release WHERE singleton`).Scan(&retrieval); err != nil {
				t.Fatal(err)
			}
			config := source.Config().ConnConfig
			dump := filepath.Join(t.TempDir(), "frameworks.dump")
			pgCommand(t, config, dumpPath, nil, "-Fc", "-Z", "zstd:1", "--no-owner", "--no-privileges", "--no-comments", "--file", dump, config.Database)
			wants := map[int]string{1: unsupported, 2: differs, 3: differs, 4: unsupported}
			wants[tc.schema] = tc.want
			for version, want := range wants {
				if got := frameworksDumpCheck(t, restorePath, dump, version, retrieval); got != want {
					t.Fatalf("dump of %s checked as schema %d: got %q, want %q", tc.name, version, got, want)
				}
			}
		})
	}
}

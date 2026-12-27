package frameworks

import (
	"errors"
	"fmt"
	"slices"
)

const (
	SchemaVersion     = 2
	bodyBlocksVersion = 3
)

var ErrUnsupportedSchemaVersion = errors.New("unsupported frameworks schema version")

var (
	schemaTextSources         = []string{"structured", "pdf_text", "ocr", "ocr_agent_corrected"}
	schemaEvidenceTextSources = []string{"ocr", "ocr_agent_corrected"}
)

func SupportedSchemaVersions() []int { return []int{SchemaVersion, bodyBlocksVersion} }

func StoresBodyBlocks(version int) bool { return version >= bodyBlocksVersion }

func requireVersion(version int) error {
	if !slices.Contains(SupportedSchemaVersions(), version) {
		return fmt.Errorf("frameworks schema version %d: %w", version, ErrUnsupportedSchemaVersion)
	}
	return nil
}

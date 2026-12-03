package frameworks

import (
	"errors"
	"fmt"
)

const SchemaVersion = 2

var ErrUnsupportedSchemaVersion = errors.New("unsupported frameworks schema version")

var (
	schemaTextSources         = []string{"structured", "pdf_text", "ocr", "ocr_agent_corrected"}
	schemaEvidenceTextSources = []string{"ocr", "ocr_agent_corrected"}
)

func SupportedSchemaVersions() []int { return []int{SchemaVersion} }

func requireVersion(version int) error {
	if version != SchemaVersion {
		return fmt.Errorf("frameworks schema version %d: %w", version, ErrUnsupportedSchemaVersion)
	}
	return nil
}

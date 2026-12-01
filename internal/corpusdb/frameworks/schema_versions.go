package frameworks

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const SchemaVersion = 1

var ErrUnsupportedSchemaVersion = errors.New("unsupported frameworks schema version")

type ddlVersion struct {
	textSources         []string
	evidenceTextSources []string
}

func SupportedSchemaVersions() []int { return []int{1, 2} }

func ddlFor(version int) (ddlVersion, error) {
	sources := []string{"structured", "pdf_text", "ocr"}
	switch version {
	case 1:
		return ddlVersion{textSources: sources}, nil
	case 2:
		return ddlVersion{
			textSources:         append(sources, "ocr_agent_corrected"),
			evidenceTextSources: []string{"ocr", "ocr_agent_corrected"},
		}, nil
	}
	return ddlVersion{}, fmt.Errorf("frameworks schema version %d: %w", version, ErrUnsupportedSchemaVersion)
}

func (d ddlVersion) render(sql string, version int) string {
	provenance := ""
	if len(d.evidenceTextSources) > 0 {
		provenance = ",\n text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN (" + sqlList(d.evidenceTextSources) + "))"
	}
	return strings.NewReplacer(
		"{{schema_version}}", strconv.Itoa(version),
		"{{text_sources}}", sqlList(d.textSources),
		"{{evidence_provenance}}", provenance,
	).Replace(sql)
}

func sqlList(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = "'" + value + "'"
	}
	return strings.Join(quoted, ",")
}

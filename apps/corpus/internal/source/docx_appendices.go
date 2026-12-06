package source

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type DOCXAppendix struct {
	Key               string `yaml:"key" json:"key"`
	Number            string `yaml:"number" json:"number"`
	ID                string `yaml:"id" json:"id"`
	FileSHA256        string `yaml:"file_sha256" json:"file_sha256"`
	Title             string `yaml:"title" json:"title"`
	Reviewed          string `yaml:"reviewed" json:"reviewed"`
	BodyRecipeSHA256  string `yaml:"body_recipe_sha256" json:"body_recipe_sha256"`
	BodyExtractSHA256 string `yaml:"body_extract_sha256" json:"body_extract_sha256"`
}

func ParseDOCXAppendices(data []byte) ([]DOCXAppendix, error) {
	if len(data) > 1<<20 {
		return nil, fmt.Errorf("DOCX registry exceeds 1 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode DOCX registry: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("DOCX registry has trailing document or invalid YAML")
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.SequenceNode || doc.Content[0].Tag != "!!seq" {
		return nil, fmt.Errorf("DOCX registry must be a sequence")
	}
	rows := doc.Content[0].Content
	if len(rows) > 1000 {
		return nil, fmt.Errorf("DOCX registry exceeds 1000 entries")
	}
	entries := make([]DOCXAppendix, 0, len(rows))
	files := make(map[[2]string]bool)
	counts := make(map[string]int)
	bindings := make(map[string][3]string)
	keyPattern := regexp.MustCompile(`^vn:(vbpl|chinhphu):[0-9]+$`)
	idPattern := regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	hashPattern := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, row := range rows {
		if row.Kind != yaml.MappingNode || row.Tag != "!!map" || len(row.Content) != 16 {
			return nil, fmt.Errorf("DOCX registry entry must contain eight fields")
		}
		fields := make(map[string]string, 8)
		for i := 0; i < len(row.Content); i += 2 {
			key, value := row.Content[i], row.Content[i+1]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || value.Kind != yaml.ScalarNode || (value.Tag != "!!str" && (key.Value != "reviewed" || value.Tag != "!!timestamp")) {
				return nil, fmt.Errorf("invalid DOCX registry field")
			}
			if _, exists := fields[key.Value]; exists {
				return nil, fmt.Errorf("duplicate DOCX registry field %q", key.Value)
			}
			switch key.Value {
			case "key", "number", "id", "file_sha256", "title", "reviewed", "body_recipe_sha256", "body_extract_sha256":
			default:
				return nil, fmt.Errorf("unknown DOCX registry field %q", key.Value)
			}
			fields[key.Value] = value.Value
		}
		e := DOCXAppendix{Key: fields["key"], Number: fields["number"], ID: fields["id"], FileSHA256: fields["file_sha256"], Title: fields["title"], Reviewed: fields["reviewed"], BodyRecipeSHA256: fields["body_recipe_sha256"], BodyExtractSHA256: fields["body_extract_sha256"]}
		if !keyPattern.MatchString(e.Key) || strings.TrimSpace(e.Number) == "" || strings.TrimSpace(e.Number) != e.Number || strings.TrimSpace(e.Title) == "" || (!idPattern.MatchString(e.ID) || e.ID == "body") || !hashPattern.MatchString(e.FileSHA256) || !hashPattern.MatchString(e.BodyRecipeSHA256) || !hashPattern.MatchString(e.BodyExtractSHA256) {
			return nil, fmt.Errorf("invalid DOCX registry values")
		}
		date, err := time.Parse("2006-01-02", e.Reviewed)
		if err != nil || date.Year() == 0 || date.Format("2006-01-02") != e.Reviewed {
			return nil, fmt.Errorf("invalid DOCX registry review date")
		}
		if len(entries) > 0 {
			prev := entries[len(entries)-1]
			if e.Key < prev.Key || (e.Key == prev.Key && e.ID <= prev.ID) {
				return nil, fmt.Errorf("DOCX registry entries must have unique sorted identities")
			}
		}
		binding := [3]string{e.Number, e.BodyRecipeSHA256, e.BodyExtractSHA256}
		if prior, exists := bindings[e.Key]; exists && prior != binding {
			return nil, fmt.Errorf("conflicting DOCX registry document binding")
		}
		file := [2]string{e.Key, e.FileSHA256}
		if files[file] {
			return nil, fmt.Errorf("repeated DOCX registry file binding")
		}
		counts[e.Key]++
		if counts[e.Key] > 20 {
			return nil, fmt.Errorf("DOCX registry exceeds 20 entries per document")
		}
		bindings[e.Key] = binding
		files[file] = true
		entries = append(entries, e)
	}
	return entries, nil
}

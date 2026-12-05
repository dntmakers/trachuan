package chunk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Node struct {
	NodeID       string  `json:"node_id"`
	ParentNodeID *string `json:"parent_node_id"`
	Kind         string  `json:"kind"`
	Label        string  `json:"label"`
	Heading      string  `json:"heading"`
	Ordinal      int     `json:"ordinal"`
	Path         string  `json:"path"`
	Text         string  `json:"text"`
}

type Meta struct {
	Key, Number, Title, DocType, EffFrom, IssueDate string
}

type File struct {
	Version       int     `json:"version"`
	DocumentKey   string  `json:"document_key"`
	FetchSHA256   string  `json:"fetch_sha256"`
	ExtractSHA256 string  `json:"extract_sha256"`
	Chunks        []Chunk `json:"chunks"`
}

type Chunk struct {
	Ordinal           int                `json:"ordinal"`
	NodeID            string             `json:"node_id"`
	Anchor            string             `json:"anchor"`
	ContextPrefix     string             `json:"context_prefix"`
	Content           string             `json:"content"`
	RoughTokens       int                `json:"rough_tokens"`
	Spans             []Span             `json:"spans"`
	LexicalExclusions []LexicalExclusion `json:"lexical_exclusions,omitempty"`
}

type LexicalExclusion struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func (exclusion *LexicalExclusion) UnmarshalJSON(data []byte) error {
	var value struct {
		Start *int `json:"start"`
		End   *int `json:"end"`
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value.Start == nil || value.End == nil {
		return fmt.Errorf("missing lexical exclusion endpoint")
	}
	exclusion.Start = *value.Start
	exclusion.End = *value.End
	return nil
}

type Span struct {
	NodeID       string `json:"node_id"`
	Start        int    `json:"start"`
	End          int    `json:"end"`
	ContentStart int    `json:"content_start"`
	ContentEnd   int    `json:"content_end"`
	Role         string `json:"role"`
}

type Gap struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type Range struct {
	NodeID string `json:"node_id"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

type Omission struct {
	NodeID      string `json:"node_id"`
	Start       int    `json:"start"`
	End         int    `json:"end"`
	Reason      string `json:"reason"`
	KeptOrdinal *int   `json:"kept_ordinal"`
}

type Coverage struct {
	Version          int        `json:"version"`
	DocumentKey      string     `json:"document_key"`
	Gaps             []Gap      `json:"gaps"`
	Omissions        []Omission `json:"omissions"`
	CoveredRanges    []Range    `json:"covered_ranges"`
	WhitespaceRanges []Range    `json:"whitespace_ranges"`
}

func (f File) MarshalJSON() ([]byte, error) {
	type chunkV1 struct {
		Ordinal       int    `json:"ordinal"`
		NodeID        string `json:"node_id"`
		Anchor        string `json:"anchor"`
		ContextPrefix string `json:"context_prefix"`
		Content       string `json:"content"`
		RoughTokens   int    `json:"rough_tokens"`
		Spans         []Span `json:"spans"`
	}
	type chunkV2 struct {
		Ordinal           int                `json:"ordinal"`
		NodeID            string             `json:"node_id"`
		Anchor            string             `json:"anchor"`
		ContextPrefix     string             `json:"context_prefix"`
		Content           string             `json:"content"`
		RoughTokens       int                `json:"rough_tokens"`
		Spans             []Span             `json:"spans"`
		LexicalExclusions []LexicalExclusion `json:"lexical_exclusions"`
	}
	type fileV1 struct {
		Version       int       `json:"version"`
		DocumentKey   string    `json:"document_key"`
		FetchSHA256   string    `json:"fetch_sha256"`
		ExtractSHA256 string    `json:"extract_sha256"`
		Chunks        []chunkV1 `json:"chunks"`
	}
	type fileV2 struct {
		Version       int       `json:"version"`
		DocumentKey   string    `json:"document_key"`
		FetchSHA256   string    `json:"fetch_sha256"`
		ExtractSHA256 string    `json:"extract_sha256"`
		Chunks        []chunkV2 `json:"chunks"`
	}
	if f.Version != 2 {
		legacy := fileV1{Version: f.Version, DocumentKey: f.DocumentKey, FetchSHA256: f.FetchSHA256, ExtractSHA256: f.ExtractSHA256}
		if f.Chunks != nil {
			legacy.Chunks = make([]chunkV1, len(f.Chunks))
		}
		for i, c := range f.Chunks {
			legacy.Chunks[i] = chunkV1{c.Ordinal, c.NodeID, c.Anchor, c.ContextPrefix, c.Content, c.RoughTokens, c.Spans}
		}
		return json.Marshal(legacy)
	}
	candidate := fileV2{Version: f.Version, DocumentKey: f.DocumentKey, FetchSHA256: f.FetchSHA256, ExtractSHA256: f.ExtractSHA256, Chunks: make([]chunkV2, len(f.Chunks))}
	for i, c := range f.Chunks {
		if err := validateLexicalExclusions(c.Content, c.LexicalExclusions); err != nil {
			return nil, fmt.Errorf("chunk %d: %w", i, err)
		}
		candidate.Chunks[i] = chunkV2{c.Ordinal, c.NodeID, c.Anchor, c.ContextPrefix, c.Content, c.RoughTokens, c.Spans, c.LexicalExclusions}
	}
	return json.Marshal(candidate)
}

func validateLexicalExclusions(content string, exclusions []LexicalExclusion) error {
	if exclusions == nil {
		return fmt.Errorf("missing lexical exclusions")
	}
	contentRunes := []rune(content)
	previousEnd := -1
	for _, exclusion := range exclusions {
		if exclusion.Start < 0 || exclusion.Start >= exclusion.End || exclusion.End > len(contentRunes) {
			return fmt.Errorf("invalid lexical exclusion")
		}
		if previousEnd >= exclusion.Start {
			return fmt.Errorf("overlapping or touching lexical exclusions")
		}
		previousEnd = exclusion.End
	}
	return nil
}

func ReadArtifact(dir string) (File, Coverage, error) {
	var file File
	var coverage Coverage
	for _, entry := range []struct {
		name  string
		value any
	}{{"chunks.json", &file}, {"coverage.json", &coverage}} {
		data, err := os.ReadFile(filepath.Join(dir, entry.name))
		if err != nil {
			return File{}, Coverage{}, fmt.Errorf("read %s: %w", entry.name, err)
		}
		if err := json.Unmarshal(data, entry.value); err != nil {
			return File{}, Coverage{}, fmt.Errorf("decode %s: %w", entry.name, err)
		}
	}
	if file.Version != 1 && file.Version != 2 {
		return File{}, Coverage{}, fmt.Errorf("unsupported chunk artifact version %d", file.Version)
	}
	if file.Version == 2 {
		for i, c := range file.Chunks {
			if err := validateLexicalExclusions(c.Content, c.LexicalExclusions); err != nil {
				return File{}, Coverage{}, fmt.Errorf("chunk %d: %w", i, err)
			}
		}
	}
	return file, coverage, nil
}

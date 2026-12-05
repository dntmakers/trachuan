package chunk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type transcriptionParagraph struct {
	Text    string
	Ordinal int
	Table   *bool
}

type transcriptionProvision struct {
	Kind         string
	Text         string
	StartOrdinal int
	EndOrdinal   int
	NodeID       string
	Anchor       string
	ParentAnchor string
}

type transcriptionRecord struct {
	TextSource string `json:"text_source"`
	Paragraphs []transcriptionParagraph
	Provisions []transcriptionProvision
}

type provenanceNode struct {
	node      Node
	provision transcriptionProvision
	start     int
	end       int
	article   bool
}

type contentRange struct {
	chunk int
	start int
	end   int
}

func projectLexicalExclusions(extractDir string, nodes []Node, chunks []Chunk, coverage Coverage) ([]Chunk, error) {
	data, err := os.ReadFile(filepath.Join(extractDir, "text.json"))
	if err != nil {
		return nil, fmt.Errorf("read transcription provenance: %w", err)
	}
	var record transcriptionRecord
	if err = json.Unmarshal(data, &record); err != nil {
		return nil, fmt.Errorf("decode transcription provenance: %w", err)
	}
	if record.TextSource == "" {
		return nil, fmt.Errorf("missing transcription text source")
	}
	out := make([]Chunk, len(chunks))
	for i, c := range chunks {
		out[i] = c
		out[i].LexicalExclusions = []LexicalExclusion{}
	}
	if record.TextSource != "html_transcription" {
		if record.TextSource != "source_tree" && record.TextSource != "ocr" && record.TextSource != "pdf_text" && record.TextSource != "none" {
			return nil, fmt.Errorf("unsupported transcription text source %q", record.TextSource)
		}
		return out, nil
	}
	provenance, err := validateTranscriptionProvenance(nodes, record)
	if err != nil {
		return nil, err
	}
	for ci, c := range chunks {
		if err = validateChunkSpanOrder(c, provenance); err != nil {
			return nil, fmt.Errorf("chunk %d: %w", ci, err)
		}
		content := []rune(c.Content)
		covered := make([]bool, len(content))
		sourceOffsets := make([]int, len(content))
		for i := range sourceOffsets {
			sourceOffsets[i] = -1
		}
		for _, span := range c.Spans {
			node, ok := provenance[span.NodeID]
			if !ok {
				return nil, fmt.Errorf("chunk %d span has unknown node %q", ci, span.NodeID)
			}
			if err = validateSourceSpan(node.node, c, span); err != nil {
				return nil, fmt.Errorf("chunk %d span for %q: %w", ci, span.NodeID, err)
			}
			for delta := 0; delta < span.End-span.Start; delta++ {
				contentOffset := span.ContentStart + delta
				sourceOffset := node.start + span.Start + delta
				if sourceOffsets[contentOffset] >= 0 && sourceOffsets[contentOffset] != sourceOffset {
					return nil, fmt.Errorf("chunk %d content offset %d has conflicting source aliases", ci, contentOffset)
				}
				sourceOffsets[contentOffset] = sourceOffset
			}
			for i := span.ContentStart; i < span.ContentEnd; i++ {
				covered[i] = true
			}
		}
		for i, r := range content {
			if !covered[i] && !unicode.IsSpace(r) {
				return nil, fmt.Errorf("chunk %d has unmapped content at offset %d", ci, i)
			}
		}
	}
	omissions, err := validateProvenanceCoverage(provenance, chunks, coverage)
	if err != nil {
		return nil, err
	}
	var excluded, protected []contentRange
	for nodeID, source := range provenance {
		if source.article {
			protected = append(protected, mapSourceRange(nodeID, 0, source.end-source.start, chunks)...)
		}
		if source.provision.Kind != "other" || source.article {
			continue
		}
		offset := 0
		sourceRunes := []rune(source.node.Text)
		for ordinal := source.provision.StartOrdinal; ordinal <= source.provision.EndOrdinal; ordinal++ {
			paragraph := record.Paragraphs[ordinal-1]
			length := len([]rune(paragraph.Text))
			if *paragraph.Table {
				mapped, sourceMapped := mapSourceInterval(nodeID, offset, offset+length, chunks)
				for i, isMapped := range sourceMapped {
					if !isMapped && !isSourceOmitted(omissions[nodeID], offset+i) && !unicode.IsSpace(sourceRunes[offset+i]) {
						return nil, fmt.Errorf("table paragraph %d has an unprovenanced retained rune", ordinal)
					}
				}
				excluded = append(excluded, mapped...)
			}
			offset += length + 1
		}
	}
	for ci := range out {
		exclusions := mergeContentRanges(excluded, ci)
		preserved := mergeContentRanges(protected, ci)
		projected := subtractContentRanges(exclusions, preserved)
		if projected == nil {
			projected = []LexicalExclusion{}
		}
		out[ci].LexicalExclusions = projected
	}
	return out, nil
}

func validateTranscriptionProvenance(nodes []Node, record transcriptionRecord) (map[string]provenanceNode, error) {
	if record.Paragraphs == nil || record.Provisions == nil || len(record.Paragraphs) == 0 {
		return nil, fmt.Errorf("missing transcription paragraphs or provisions")
	}
	for i, paragraph := range record.Paragraphs {
		if paragraph.Ordinal != i+1 || paragraph.Text == "" || paragraph.Table == nil {
			return nil, fmt.Errorf("invalid transcription paragraph %d", i+1)
		}
	}
	if _, err := tree(nodes); err != nil {
		return nil, fmt.Errorf("invalid provision ancestry: %w", err)
	}
	byNode := make(map[string]Node, len(nodes))
	byAnchor := make(map[string]Node, len(nodes))
	for _, node := range nodes {
		if node.Path == "" || byAnchor[node.Path].NodeID != "" {
			return nil, fmt.Errorf("missing or repeated provision anchor %q", node.Path)
		}
		byNode[node.NodeID] = node
		byAnchor[node.Path] = node
	}
	if len(record.Provisions) != len(nodes) {
		return nil, fmt.Errorf("transcription provision count mismatch")
	}
	paragraphOffsets := make([]int, len(record.Paragraphs)+1)
	for i, paragraph := range record.Paragraphs {
		paragraphOffsets[i+1] = paragraphOffsets[i] + len([]rune(paragraph.Text)) + 1
	}
	result := make(map[string]provenanceNode, len(nodes))
	seen := make(map[string]bool, len(record.Provisions))
	for _, provision := range record.Provisions {
		node, ok := byNode[provision.NodeID]
		if !ok || seen[provision.NodeID] || provision.Kind != node.Kind || provision.Anchor != node.Path {
			return nil, fmt.Errorf("missing or inconsistent transcription provision %q", provision.NodeID)
		}
		seen[provision.NodeID] = true
		if provision.StartOrdinal < 1 || provision.EndOrdinal < provision.StartOrdinal || provision.EndOrdinal > len(record.Paragraphs) {
			return nil, fmt.Errorf("invalid paragraph interval for provision %q", provision.NodeID)
		}
		start := paragraphOffsets[provision.StartOrdinal-1]
		end := paragraphOffsets[provision.EndOrdinal] - 1
		var text strings.Builder
		for ordinal := provision.StartOrdinal; ordinal <= provision.EndOrdinal; ordinal++ {
			if ordinal > provision.StartOrdinal {
				text.WriteByte('\n')
			}
			text.WriteString(record.Paragraphs[ordinal-1].Text)
		}
		if text.String() != provision.Text || provision.Text != node.Text {
			return nil, fmt.Errorf("provision text does not match transcription paragraphs for %q", provision.NodeID)
		}
		if provision.ParentAnchor == "" {
			if node.ParentNodeID != nil {
				return nil, fmt.Errorf("transcription ancestry missing parent for %q", provision.NodeID)
			}
		} else {
			parent, found := byAnchor[provision.ParentAnchor]
			if !found || node.ParentNodeID == nil || *node.ParentNodeID != parent.NodeID {
				return nil, fmt.Errorf("transcription ancestry mismatch for %q", provision.NodeID)
			}
		}
		result[node.NodeID] = provenanceNode{node: node, provision: provision, start: start, end: end}
	}
	if len(result) != len(nodes) {
		return nil, fmt.Errorf("transcription provenance omits a provision")
	}
	for id, source := range result {
		for current := source.node; ; {
			if current.Kind == "dieu" {
				source.article = true
				break
			}
			if current.ParentNodeID == nil {
				break
			}
			current = byNode[*current.ParentNodeID]
		}
		result[id] = source
	}
	return result, nil
}

func validateSourceSpan(node Node, c Chunk, span Span) error {
	source := []rune(node.Text)
	content := []rune(c.Content)
	if span.Start < 0 || span.Start >= span.End || span.End > len(source) || span.ContentStart < 0 || span.ContentStart >= span.ContentEnd || span.ContentEnd > len(content) || span.End-span.Start != span.ContentEnd-span.ContentStart {
		return fmt.Errorf("invalid source or content bounds")
	}
	for i := 0; i < span.End-span.Start; i++ {
		if source[span.Start+i] != content[span.ContentStart+i] {
			return fmt.Errorf("source and content text differ")
		}
	}
	return nil
}

func mapSourceRange(nodeID string, start, end int, chunks []Chunk) []contentRange {
	mapped, _ := mapSourceInterval(nodeID, start, end, chunks)
	return mapped
}

func mapSourceInterval(nodeID string, start, end int, chunks []Chunk) ([]contentRange, []bool) {
	covered := make([]bool, end-start)
	var mapped []contentRange
	for ci, c := range chunks {
		for _, span := range c.Spans {
			if span.NodeID != nodeID {
				continue
			}
			lo := max(start, span.Start)
			hi := min(end, span.End)
			if lo >= hi {
				continue
			}
			contentStart := span.ContentStart + lo - span.Start
			contentEnd := contentStart + hi - lo
			mapped = append(mapped, contentRange{chunk: ci, start: contentStart, end: contentEnd})
			for i := lo; i < hi; i++ {
				covered[i-start] = true
			}
		}
	}
	return mapped, covered
}

func mergeContentRanges(ranges []contentRange, chunkIndex int) []LexicalExclusion {
	selected := make([]contentRange, 0)
	for _, interval := range ranges {
		if interval.chunk == chunkIndex {
			selected = append(selected, interval)
		}
	}
	sort.Slice(selected, func(i, j int) bool {
		if selected[i].start != selected[j].start {
			return selected[i].start < selected[j].start
		}
		return selected[i].end < selected[j].end
	})
	var merged []LexicalExclusion
	for _, interval := range selected {
		if len(merged) == 0 || interval.start > merged[len(merged)-1].End {
			merged = append(merged, LexicalExclusion{Start: interval.start, End: interval.end})
			continue
		}
		if interval.end > merged[len(merged)-1].End {
			merged[len(merged)-1].End = interval.end
		}
	}
	return merged
}

func subtractContentRanges(exclusions, preserved []LexicalExclusion) []LexicalExclusion {
	for _, keep := range preserved {
		var next []LexicalExclusion
		for _, exclusion := range exclusions {
			if keep.End <= exclusion.Start || keep.Start >= exclusion.End {
				next = append(next, exclusion)
				continue
			}
			if keep.Start > exclusion.Start {
				next = append(next, LexicalExclusion{Start: exclusion.Start, End: keep.Start})
			}
			if keep.End < exclusion.End {
				next = append(next, LexicalExclusion{Start: keep.End, End: exclusion.End})
			}
		}
		exclusions = next
	}
	return exclusions
}

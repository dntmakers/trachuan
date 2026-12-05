package chunk

import (
	"fmt"
	"sort"
)

type spanOrder struct {
	sourceEnd  int
	contentEnd int
}

type sourceOffset struct {
	start int
	end   int
}

type sourceSequenceKey struct {
	owner string
	node  string
}

type sourceSequence struct {
	lastEnd int
	seen    map[sourceOffset]int
}

func validateCanonicalSourceSequence(chunks []Chunk) error {
	sequences := make(map[sourceSequenceKey]sourceSequence)
	previousOrdinal := -1
	for ci, c := range chunks {
		if c.Ordinal <= previousOrdinal {
			return fmt.Errorf("chunk ordinals are not increasing")
		}
		previousOrdinal = c.Ordinal
		for _, span := range c.Spans {
			sequenceKey := sourceSequenceKey{owner: c.NodeID, node: span.NodeID}
			sequence := sequences[sequenceKey]
			if sequence.seen == nil {
				sequence.seen = make(map[sourceOffset]int)
			}
			rangeKey := sourceOffset{start: span.Start, end: span.End}
			if firstChunk, exists := sequence.seen[rangeKey]; exists {
				if firstChunk == ci {
					return fmt.Errorf("source offset repeats within chunk %d for owner %q node %q", ci, c.NodeID, span.NodeID)
				}
				continue
			}
			if span.Start < sequence.lastEnd {
				return fmt.Errorf("source offsets go backwards across chunks for owner %q node %q", c.NodeID, span.NodeID)
			}
			if span.End > sequence.lastEnd {
				sequence.lastEnd = span.End
			}
			sequence.seen[rangeKey] = ci
			sequences[sequenceKey] = sequence
		}
	}
	return nil
}

func validateChunkSpanOrder(c Chunk, provenance map[string]provenanceNode) error {
	owner, ok := provenance[c.NodeID]
	if !ok {
		return fmt.Errorf("chunk has unknown owner %q", c.NodeID)
	}
	lastContentStart := -1
	lastByNode := make(map[string]spanOrder)
	for _, span := range c.Spans {
		if span.ContentStart < lastContentStart {
			return fmt.Errorf("chunk spans are out of content order")
		}
		lastContentStart = span.ContentStart
		source, found := provenance[span.NodeID]
		if !found || (!isAncestorNode(owner.node, source.node.NodeID, provenance) && !isAncestorNode(source.node, owner.node.NodeID, provenance)) {
			return fmt.Errorf("span node %q is outside chunk owner ancestry", span.NodeID)
		}
		if previous, found := lastByNode[span.NodeID]; found && (span.Start < previous.sourceEnd || span.ContentStart < previous.contentEnd) {
			return fmt.Errorf("chunk repeats or reorders source offsets for node %q", span.NodeID)
		}
		lastByNode[span.NodeID] = spanOrder{sourceEnd: span.End, contentEnd: span.ContentEnd}
	}
	return nil
}

func isAncestorNode(ancestor Node, descendantID string, provenance map[string]provenanceNode) bool {
	current := provenance[descendantID].node
	for {
		if current.NodeID == ancestor.NodeID {
			return true
		}
		if current.ParentNodeID == nil {
			return false
		}
		current = provenance[*current.ParentNodeID].node
	}
}

func validateProvenanceCoverage(provenance map[string]provenanceNode, chunks []Chunk, coverage Coverage) (map[string][]Range, error) {
	if err := validateCanonicalSourceSequence(chunks); err != nil {
		return nil, err
	}
	actual := make(map[string][]Range, len(provenance))
	declared := make(map[string][]Range, len(provenance))
	omissions := make(map[string][]Range, len(provenance))
	for _, c := range chunks {
		for _, span := range c.Spans {
			actual[span.NodeID] = append(actual[span.NodeID], Range{NodeID: span.NodeID, Start: span.Start, End: span.End})
		}
	}
	for _, covered := range coverage.CoveredRanges {
		if _, ok := provenance[covered.NodeID]; !ok {
			return nil, fmt.Errorf("coverage has unknown node %q", covered.NodeID)
		}
		declared[covered.NodeID] = append(declared[covered.NodeID], covered)
	}
	for _, omission := range coverage.Omissions {
		if _, ok := provenance[omission.NodeID]; !ok {
			return nil, fmt.Errorf("omission has unknown node %q", omission.NodeID)
		}
		omissions[omission.NodeID] = append(omissions[omission.NodeID], Range{NodeID: omission.NodeID, Start: omission.Start, End: omission.End})
	}
	for id, source := range provenance {
		limit := len([]rune(source.node.Text))
		actualRanges, err := normalizeSourceRanges(actual[id], limit)
		if err != nil {
			return nil, fmt.Errorf("chunk spans for %q: %w", id, err)
		}
		declaredRanges, err := normalizeSourceRanges(declared[id], limit)
		if err != nil {
			return nil, fmt.Errorf("coverage ranges for %q: %w", id, err)
		}
		if !sameSourceRanges(actualRanges, declaredRanges) {
			return nil, fmt.Errorf("chunk spans disagree with coverage for %q", id)
		}
		omissions[id], err = normalizeSourceRanges(omissions[id], limit)
		if err != nil {
			return nil, fmt.Errorf("omissions for %q: %w", id, err)
		}
	}
	return omissions, nil
}

func normalizeSourceRanges(ranges []Range, limit int) ([]Range, error) {
	ordered := append([]Range(nil), ranges...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Start != ordered[j].Start {
			return ordered[i].Start < ordered[j].Start
		}
		return ordered[i].End < ordered[j].End
	})
	var merged []Range
	for _, interval := range ordered {
		if interval.Start < 0 || interval.Start >= interval.End || interval.End > limit {
			return nil, fmt.Errorf("invalid source range")
		}
		if len(merged) == 0 || interval.Start > merged[len(merged)-1].End {
			merged = append(merged, interval)
			continue
		}
		if interval.End > merged[len(merged)-1].End {
			merged[len(merged)-1].End = interval.End
		}
	}
	return merged, nil
}

func sameSourceRanges(left, right []Range) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].Start != right[i].Start || left[i].End != right[i].End {
			return false
		}
	}
	return true
}

func isSourceOmitted(ranges []Range, offset int) bool {
	index := sort.Search(len(ranges), func(i int) bool { return ranges[i].End > offset })
	return index < len(ranges) && ranges[index].Start <= offset
}

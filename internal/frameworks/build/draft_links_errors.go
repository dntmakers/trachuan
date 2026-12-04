package build

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/knowledge"
)

type draftClaimIdentity struct {
	control  knowledge.ControlKey
	key      string
	anchor   string
	relation string
}

type existingKnowledgeIndex struct {
	otherCountryIDs          map[string]bool
	otherCountryClaims       map[draftClaimIdentity]bool
	sameCountryClaimByID     map[string]draftClaimIdentity
	sameCountryBatchByID     map[string]string
	sameCountryBatchCount    map[string]int
	sameCountryBatchSampleOf map[string]int
}

func claimOf(link knowledge.ControlLawLink) draftClaimIdentity {
	return draftClaimIdentity{
		control:  link.Control,
		key:      link.TargetKey,
		anchor:   link.TargetAnchor,
		relation: link.RelationKind,
	}
}

func indexExistingKnowledge(country string, files map[string]knowledge.File) existingKnowledgeIndex {
	idx := existingKnowledgeIndex{
		otherCountryIDs:          make(map[string]bool),
		otherCountryClaims:       make(map[draftClaimIdentity]bool),
		sameCountryClaimByID:     make(map[string]draftClaimIdentity),
		sameCountryBatchByID:     make(map[string]string),
		sameCountryBatchCount:    make(map[string]int),
		sameCountryBatchSampleOf: make(map[string]int),
	}
	recordSameBatch := func(id string, r knowledge.Reviewed) {
		if r.Batch == "" {
			return
		}
		idx.sameCountryBatchByID[id] = r.Batch
		idx.sameCountryBatchCount[r.Batch]++
		idx.sameCountryBatchSampleOf[r.Batch] = r.SampleOf
	}
	for cc, file := range files {
		if cc == country {
			for _, d := range file.Decisions {
				recordSameBatch(d.ID, d.Reviewed)
			}
			for _, c := range file.Claims {
				recordSameBatch(c.ID, c.Reviewed)
			}
			for _, l := range file.ControlLawLinks {
				idx.sameCountryClaimByID[l.ID] = claimOf(l)
				recordSameBatch(l.ID, l.Reviewed)
			}
			continue
		}
		for _, d := range file.Decisions {
			idx.otherCountryIDs[d.ID] = true
		}
		for _, c := range file.Claims {
			idx.otherCountryIDs[c.ID] = true
		}
		for _, l := range file.ControlLawLinks {
			idx.otherCountryIDs[l.ID] = true
			idx.otherCountryClaims[claimOf(l)] = true
		}
	}
	return idx
}

func attributeMergedProblem(
	problem string,
	drafts []knowledge.ControlLawLink,
	draftIndexByID map[string]int,
	draftByClaim map[draftClaimIdentity]int,
	draftsByBatch map[string][]int,
	existingIdx existingKnowledgeIndex,
	failures []string,
	fileFailures *[]string,
) {
	if problem == "file exceeds 8 MiB" || strings.HasPrefix(problem, "file has more than ") {
		appendUniqueLine(fileFailures, problem)
		return
	}
	subject, rest, ok := strings.Cut(problem, ": ")
	if !ok {
		appendUniqueLine(fileFailures, "merged knowledge validation failed")
		return
	}
	entryID, _, _ := strings.Cut(subject, ".")
	switch {
	case rest == "duplicate id":
		if idx, found := draftIndexByID[entryID]; found {
			setFailureIfEmpty(failures, idx, entryID+": duplicate id")
			return
		}
	case rest == "same identity as an earlier entry":
		if idx, found := draftIndexByID[entryID]; found {
			setFailureIfEmpty(failures, idx, entryID+": same identity as an earlier entry")
			return
		}
		if claim, found := existingIdx.sameCountryClaimByID[entryID]; found {
			if idx, okDraft := draftByClaim[claim]; okDraft {
				setFailureIfEmpty(failures, idx, drafts[idx].ID+": same identity as an earlier entry")
				return
			}
		}
	case strings.HasPrefix(rest, "batch ") && strings.HasSuffix(rest, " disagrees on its sample numbers"):
		if idx, found := draftIndexByID[entryID]; found {
			setFailureIfEmpty(failures, idx, entryID+".reviewed.batch: disagrees on its sample numbers")
			return
		}
		if batch, found := existingIdx.sameCountryBatchByID[entryID]; found && len(draftsByBatch[batch]) > 0 {
			for _, idx := range draftsByBatch[batch] {
				setFailureIfEmpty(failures, idx, drafts[idx].ID+".reviewed.batch: disagrees on its sample numbers")
			}
			return
		}
	case strings.HasPrefix(rest, "batch ") && strings.HasSuffix(rest, " has more entries than sample_of"):
		if idx, found := draftIndexByID[entryID]; found {
			setFailureIfEmpty(failures, idx, entryID+".reviewed.batch: has more entries than sample_of")
			return
		}
		if batch, found := existingIdx.sameCountryBatchByID[entryID]; found && len(draftsByBatch[batch]) > 0 {
			overflow := draftsBeyondBatchLimit(draftsByBatch[batch], existingIdx.sameCountryBatchCount[batch], existingIdx.sameCountryBatchSampleOf[batch])
			for _, idx := range overflow {
				setFailureIfEmpty(failures, idx, drafts[idx].ID+".reviewed.batch: has more entries than sample_of")
			}
			return
		}
	}
	if idx, found := draftIndexByID[entryID]; found {
		setFailureIfEmpty(failures, idx, entryID+": invalid merged entry")
		return
	}
	appendUniqueLine(fileFailures, "merged knowledge validation failed")
}

func draftsBeyondBatchLimit(draftIndices []int, existingCount, sampleOf int) []int {
	allowed := sampleOf - existingCount
	if allowed < 0 {
		allowed = 0
	}
	if allowed >= len(draftIndices) {
		return draftIndices[len(draftIndices)-1:]
	}
	return draftIndices[allowed:]
}

func anyFailure(failures []string) bool {
	for _, msg := range failures {
		if msg != "" {
			return true
		}
	}
	return false
}

func appendUniqueLine(lines *[]string, line string) {
	if !slices.Contains(*lines, line) {
		*lines = append(*lines, line)
	}
}

func setFailureIfEmpty(failures []string, idx int, msg string) {
	if failures[idx] == "" {
		failures[idx] = msg
	}
}

func formatDraftCheckError(id string, err error) string {
	msg := err.Error()
	if strings.HasPrefix(msg, id+": ") {
		return msg
	}
	return id + ": " + msg
}

func writeDraftErrorLines(w io.Writer, lines []string) error {
	for _, line := range lines {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return hide("write draft errors", err)
		}
	}
	return nil
}

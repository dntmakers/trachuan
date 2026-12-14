package parse

import (
	"fmt"
	"strconv"
	"strings"
)

type cisAssessment string

type cisChecklistRow struct {
	ID, Title  string
	Assessment cisAssessment
	Page       int
}

type cisBodyHeading struct {
	hyphenWrap      int
	starts          []string
	ID, Title, Body string
	Assessment      cisAssessment
	lines           []cisLine
	Profile         bool
	Page            int
}

type cisEvidence struct {
	ID, Before, After, SourceSHA                       string
	SummaryBefore, SummaryAfter, BodyBefore, BodyAfter int
	Reviewed                                           bool
}

type cisOmission struct {
	cisEvidence
	SummaryPage int
}

type cisExceptions struct {
	gaps      []cisEvidence
	omissions []cisOmission
}

func (e cisEvidence) matches(sha string, before, after cisChecklistRow, headings []cisBodyHeading, next int) bool {
	if !e.Reviewed || e.SourceSHA != sha || next <= 0 || next >= len(headings) {
		return false
	}
	left, right := headings[next-1], headings[next]
	return e.Before == before.ID && e.Before == left.ID && e.After == after.ID && e.After == right.ID &&
		e.SummaryBefore == before.Page && e.SummaryAfter == after.Page && e.BodyBefore == left.Page && e.BodyAfter == right.Page
}

func cisBenchmarkInventory(rows []cisChecklistRow, headings []cisBodyHeading, sourceSHA string, exceptions cisExceptions) ([]Node, error) {
	if len(rows) == 0 || len(headings) == 0 || len(sourceSHA) != 64 || strings.Trim(sourceSHA, "0123456789abcdef") != "" {
		return nil, fmt.Errorf("invalid benchmark inventory")
	}
	if sourceSHA == cisAzureAIML100SHA && !cisAIMLTitle(rows, headings) {
		return nil, fmt.Errorf("invalid benchmark title wrap")
	}
	gaps := make(map[string]cisEvidence)
	omissions := make(map[string]cisOmission)
	for _, g := range exceptions.gaps {
		gaps[g.ID] = g
	}
	for _, o := range exceptions.omissions {
		omissions[o.ID] = o
	}
	if len(gaps) != len(exceptions.gaps) || len(omissions) != len(exceptions.omissions) {
		return nil, fmt.Errorf("duplicate benchmark exception")
	}
	if !cisOmissionsAbsent(headings, omissions) {
		return nil, fmt.Errorf("ambiguous benchmark omission")
	}
	last := make(map[string]int)
	seen := make(map[string]int)
	nodes := make([]Node, 0, len(headings))
	marked, assessed := 0, 0
	for i, r := range rows {
		if !cisCitation(r.ID) || r.Page <= headings[len(headings)-1].Page || (i > 0 && rows[i-1].Page > r.Page) || strings.TrimSpace(r.Title) == "" || (r.Assessment != "" && r.Assessment != "Manual" && r.Assessment != "Automated") {
			return nil, fmt.Errorf("invalid benchmark checklist row")
		}
		next := len(nodes)
		prefix, number := "", r.ID
		if p := strings.LastIndexByte(r.ID, '.'); p >= 0 {
			prefix, number = r.ID[:p], r.ID[p+1:]
		}
		parent := -1
		if prefix != "" {
			index, ok := seen[prefix]
			inBranch := func(id string) bool { return id == prefix || strings.HasPrefix(id, prefix+".") }
			if !ok || nodes[index].Kind != "section" || !inBranch(nodes[next-1].Citation) || !inBranch(rows[i-1].ID) {
				return nil, fmt.Errorf("invalid benchmark parent")
			}
			parent = index
		}
		want := last[prefix] + 1
		if number != strconv.Itoa(want) {
			missing := r.ID[:len(r.ID)-len(number)] + strconv.Itoa(want)
			gap, ok := gaps[missing]
			if !ok || i == 0 || number != strconv.Itoa(want+1) || !gap.matches(sourceSHA, rows[i-1], r, headings, next) {
				return nil, fmt.Errorf("invalid benchmark sibling sequence")
			}
			delete(gaps, missing)
			want++
		}
		last[prefix] = want
		if o, ok := omissions[r.ID]; ok {
			if i == 0 || i+1 >= len(rows) || r.Page != o.SummaryPage || !o.matches(sourceSHA, rows[i-1], rows[i+1], headings, next) {
				return nil, fmt.Errorf("invalid benchmark omission")
			}
			delete(omissions, r.ID)
			continue
		}
		if next >= len(headings) {
			return nil, fmt.Errorf("missing benchmark heading")
		}
		h := headings[next]
		if (sourceSHA == cisAzureCompute201SHA || sourceSHA == cisAzureDatabase201SHA || sourceSHA == cisAzureStorage201SHA) && cisComputeTitle(h.Title) != cisComputeTitle(r.Title) {
			return nil, fmt.Errorf("benchmark title mismatch")
		}
		if next > 0 && headings[next-1].Page >= h.Page && (sourceSHA != cisAzureCompute201SHA || !cisComputeSequence(headings, next)) {
			return nil, fmt.Errorf("benchmark heading mismatch")
		}
		if h.ID != r.ID || h.Assessment != r.Assessment || h.Profile != (h.Assessment != "") || strings.TrimSpace(h.Title) == "" || h.Page < 2 {
			return nil, fmt.Errorf("benchmark heading mismatch")
		}
		if r.Assessment != "" {
			marked++
		}
		kind := "section"
		if h.Profile {
			kind = "recommendation"
			assessed++
		}
		seen[r.ID] = next
		nodes = append(nodes, Node{Citation: r.ID, CitationNorm: r.ID, Kind: kind, Parent: parent, Ordinal: next, PublisherTitle: h.Title, Body: h.Body, Status: "active"})
	}
	if len(nodes) != len(headings) || marked != assessed || len(gaps) != 0 || len(omissions) != 0 {
		return nil, fmt.Errorf("unmatched benchmark inventory")
	}
	return nodes, nil
}

func cisCitation(id string) bool {
	return ValidCISBenchmarkCitation(id)
}

func ValidCISBenchmarkCitation(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, part := range strings.Split(id, ".") {
		if len(part) == 0 || part[0] < '1' || part[0] > '9' {
			return false
		}
		for i := 1; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}

func cisOmissionsAbsent(headings []cisBodyHeading, omissions map[string]cisOmission) bool {
	if len(omissions) == 0 {
		return true
	}
	for _, h := range headings {
		if _, ok := omissions[h.ID]; ok {
			return false
		}
		for _, first := range h.starts {
			if _, ok := omissions[first]; ok {
				return false
			}
		}
	}
	return true
}

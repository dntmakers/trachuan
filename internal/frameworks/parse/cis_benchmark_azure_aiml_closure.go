package parse

import (
	"fmt"
	"slices"
	"strings"
)

func cisV7Marked(rows []cisRowSpan) bool {
	for _, row := range rows {
		if row.values[0][0].text == "v7" && (len(row.values[2]) != 0 || len(row.values[3]) != 0 || len(row.values[4]) != 0) {
			return true
		}
	}
	return false
}

func cisAIMLUnmapped(h cisBodyHeading) bool {
	return h.Assessment != "" && !slices.ContainsFunc(h.lines, func(l cisLine) bool { return l.v7Marked })
}

func cisAIMLAppendixMatches(pages [][]cisLine, headings []cisBodyHeading) bool {
	if len(pages) != 4 {
		return false
	}
	for j, lines := range pages {
		if j == 0 {
			if len(lines) < 2 {
				return false
			}
			lines = lines[2:]
		}
		if len(lines) <= 3 || lines[0].text != "Set" || lines[1].text != "Recommendation Correctly" || lines[2].text != "Yes No" {
			return false
		}
		rows, err := cisAIMLAppendixRows(lines[3:], lines[2].ymax)
		if err != nil || len(rows) == 0 {
			return false
		}
		for _, row := range rows {
			i := slices.IndexFunc(headings, cisAIMLUnmapped)
			id := row.values[0][0]
			if i < 0 || id.page != 548+j || id.text != headings[i].ID {
				return false
			}
			parts := make([]string, len(row.values[1]))
			for n, l := range row.values[1] {
				parts[n] = l.text
			}
			if strings.Join(parts, " ") != headings[i].Title {
				return false
			}
			headings = headings[i+1:]
		}
	}
	return !slices.ContainsFunc(headings, cisAIMLUnmapped)
}

func cisAIMLAppendixRows(lines []cisLine, bottom float64) ([]cisRowSpan, error) {
	s := cisAIMLAppendix()
	for _, l := range lines {
		if len(l.words) == 0 || !cisAzureTokens(l) {
			return nil, fmt.Errorf("invalid benchmark appendix tokens")
		}
	}
	cols, err := s.columns(lines)
	if err != nil {
		return nil, err
	}
	rows, err := cisRowSpans(cols, cisRowRules{gaps: s.gaps, headerBottom: bottom, tolerance: s.centerTolerance, containment: s.containmentTolerance, noBlankRows: true}, nil)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		cells := row.values
		if !cisCitation(cells[0][0].text) || len(cells[2]) != 1 || len(cells[3]) != 1 || cells[2][0].text != "☐" || cells[3][0].text != "☐" {
			return nil, fmt.Errorf("invalid benchmark appendix row")
		}
	}
	return rows, nil
}

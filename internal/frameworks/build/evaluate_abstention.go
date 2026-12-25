package build

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
)

const pairedAbstentionOutput = "paired-abstention.json"

type pairedEvidence struct {
	Version int                      `json:"version"`
	Pass    bool                     `json:"pass"`
	Reason  string                   `json:"reason"`
	Sets    map[string]abstentionSet `json:"case_sets"`
}

type abstentionSet struct {
	Pass      bool             `json:"pass"`
	Reason    string           `json:"reason"`
	Positives int              `json:"positives"`
	Negatives int              `json:"negatives"`
	Previous  *openRates       `json:"previous"`
	Current   *openRates       `json:"current"`
	Flips     []abstentionFlip `json:"flips"`
}

type openRates struct {
	Positive float64 `json:"positive_answer_rate"`
	Negative float64 `json:"negative_abstention_rate"`
	Balanced float64 `json:"balanced_accuracy"`
}

type abstentionFlip struct {
	ID        string `json:"id"`
	Class     string `json:"class"`
	Mode      string `json:"mode"`
	Direction string `json:"direction"`
}

func pairedAbstention(frozen *snapshotParseInputs, prev previousReport, r EvaluationReport, cases []GoldenCase) pairedEvidence {
	result := pairedEvidence{Version: 1, Sets: map[string]abstentionSet{}}
	if r.Previous == nil || !isLowerHex64(prev.CaseFileSHA256) || !isLowerHex64(r.CaseFileSHA256) {
		result.Reason = "Missing previous report or case file digest."
		return result
	}
	var same map[string]bool
	raw, err := frozen.boundPreviousGolden(r.CaseFileSHA256, prev.CaseFileSHA256)
	if err != nil || prev.CaseFileSHA256 != r.CaseFileSHA256 && raw == nil {
		result.Reason = "Missing, unexpected or mismatched previous golden CSV."
		return result
	}
	if raw != nil {
		same = matchingQuestions(raw, cases, prev.Cases)
		if same == nil {
			result.Reason = "Incomplete frozen question evidence."
			return result
		}
	}
	old := map[string]CaseResult{}
	for _, c := range prev.Cases {
		old[c.ID] = c
	}
	rows := slices.Clone(r.Cases)
	slices.SortFunc(rows, func(a, b CaseResult) int { return strings.Compare(a.ID, b.ID) })
	result.Pass = true
	for _, set := range []string{"public", "licensed"} {
		comparison := compareAbstention(old, rows, same, set)
		result.Sets[set] = comparison
		if !comparison.Pass {
			result.Pass = false
			if result.Reason == "" {
				result.Reason = set + " paired abstention: " + comparison.Reason
			}
		}
	}
	return result
}

func matchingQuestions(raw []byte, cases []GoldenCase, prev []CaseResult) map[string]bool {
	reader := csv.NewReader(bytes.NewReader(raw))
	columns, err := goldenColumns(reader)
	if err != nil {
		return nil
	}
	old := map[string]string{}
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil
		}
		id, q := row[columns["id"]], row[columns["question"]]
		if id == "" || q == "" || old[id] != "" {
			return nil
		}
		old[id] = q
	}
	for _, c := range prev {
		if old[c.ID] == "" {
			return nil
		}
	}
	same := map[string]bool{}
	for _, c := range cases {
		if c.Question == "" {
			return nil
		}
		same[c.ID] = old[c.ID] == c.Question
	}
	return same
}

func compareAbstention(old map[string]CaseResult, rows []CaseResult, same map[string]bool, set string) abstentionSet {
	out := abstentionSet{Flips: []abstentionFlip{}}
	var previous, current openCounts
	for i, c := range rows {
		if i > 0 && rows[i-1].ID == c.ID {
			out.Reason = "Duplicate current case."
			return out
		}
		p, ok := old[c.ID]
		if !ok || !caseSetMember(c, set) || !caseSetMember(p, set) || c.Negative != p.Negative || c.Target != p.Target || same != nil && !same[c.ID] {
			continue
		}
		class := "positive"
		modes := []string{"open", "filtered"}
		if c.Negative {
			out.Negatives++
			class = "negative"
			modes = modes[:1]
		} else {
			out.Positives++
		}
		for _, mode := range modes {
			a, b := p.CaseSets[set][mode], c.CaseSets[set][mode]
			if !validAbstention(a) || !validAbstention(b) {
				out.Reason = "Missing or invalid paired outcome."
				continue
			}
			if a.Abstention != b.Abstention {
				out.Flips = append(out.Flips, abstentionFlip{ID: c.ID, Class: class, Mode: mode, Direction: a.Abstention + "_to_" + b.Abstention})
			}
			if mode == "open" {
				previous.add(a, c.Negative)
				current.add(b, c.Negative)
			}
		}
	}
	if out.Reason != "" {
		return out
	}
	if out.Negatives == 0 || out.Positives == 0 {
		out.Reason = "Missing paired class."
		return out
	}
	out.Previous = previous.rates(out.Positives, out.Negatives)
	out.Current = current.rates(out.Positives, out.Negatives)
	out.Pass = (current.answers-previous.answers)*int64(out.Negatives)+(current.abstentions-previous.abstentions)*int64(out.Positives) >= 0
	if !out.Pass {
		out.Reason = "Open balanced accuracy declined."
	}
	return out
}

func validAbstention(o CaseOutcome) bool {
	return !o.Error && (o.Abstention == "answered" || o.Abstention == "abstained")
}

type openCounts struct{ answers, abstentions int64 }

func (c *openCounts) add(o CaseOutcome, negative bool) {
	if negative && o.Abstention == "abstained" {
		c.abstentions++
	}
	if !negative && o.Abstention == "answered" {
		c.answers++
	}
}
func (c openCounts) rates(positive, negative int) *openRates {
	p, n := float64(c.answers)/float64(positive), float64(c.abstentions)/float64(negative)
	return &openRates{Positive: p, Negative: n, Balanced: (p + n) / 2}
}

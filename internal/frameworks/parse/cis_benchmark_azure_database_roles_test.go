package parse

import (
	"slices"
	"strings"
	"testing"
)

func cisDatabaseSampleRole(l *cisLine, pos cisDatabasePosition, j int) string {
	n := pos.layout
	switch pos.page {
	case 41:
		l.kind = cisLiteral
		l.grid = &cisGridLine{origin: 1}
		if n == 12 {
			return "$fern = Seed"
		}
		return []string{"$elm", "= Sprout"}[j]
	case 45:
		if n == 16 {
			return "7.1 Elm"
		}
		return "Leaf."
	case 190:
		switch n {
		case 13:
			return []string{"Control", "IG 1", "IG 2", "IG 3"}[j]
		case 16, 20:
			return "7.2 Pine"
		case 17:
			return []string{"v8", "Fern", "●", "●"}[j]
		case 22:
			return []string{"v7", "Oak", "●", "●"}[j]
		}
	case 195:
		if n == 33 {
			l.style.proportional = true
			return "Elm"
		}
	case 199:
		switch n {
		case 52:
			return []string{"9.8", "☐", "☐"}[j]
		case 56:
			return []string{"9.9", "☐", "☐"}[j]
		case 53:
			return "(Manual)"
		case 57:
			return "Petal (Automated)"
		default:
			return "Mint"
		}
	case 200:
		return []string{"10", "Lilac"}[j]
	case 215:
		return []string{"7.2", "Fern", "☐", "☐"}[j]
	case 216, 217:
		if n > 1 {
			return "37)"
		}
	case 220:
		if n == 3 {
			return []string{"02-Jan-24", "1.2.3"}[j]
		}
	}
	for i, w := range cisDatabaseWitnesses() {
		if w.page != pos.page {
			continue
		}
		switch n {
		case w.layout:
			l.style.computeWitness = i + 1
			return "Blue Fern"
		case w.layout - 4:
			l.style.proportional = true
			return "Before"
		case w.layout + 1:
			l.style.proportional = true
			return "After:"
		}
	}
	return ""
}

func TestCISBenchmark_AzureDatabaseRoles(t *testing.T) {
	for _, tc := range []struct {
		name         string
		page, layout int
		replacement  string
	}{
		{"grid prose", 41, 5, ""}, {"grid marker", 41, 12, "1."}, {"wrap start", 45, 14, "3.1"}, {"lost control id", 45, 16, "Elm"},
		{"opening", 190, 0, "9.8"}, {"assessment", 190, 1, "Oak"}, {"profile label", 190, 2, "Profiles"}, {"profile marker", 190, 4, "-"}, {"reference label", 190, 6, "References"}, {"reference one", 190, 7, "Elm"}, {"reference two", 190, 8, "•"}, {"missing dot", 190, 8, "3"}, {"not numeric", 190, 7, "A."}, {"renumber", 190, 7, "3."}, {"renumber", 190, 8, "7."}, {"controls label", 190, 10, "Controls"},
		{"header", 190, 12, "Heading"}, {"slot", 190, 13, "4"}, {"version header", 190, 14, "Heading"}, {"first control", 190, 16, "Birch"}, {"version", 190, 17, "v7"}, {"wrap", 190, 18, "1."}, {"second control", 190, 20, "Fir"}, {"second wrap", 190, 21, "2."}, {"split mark", 190, 22, "X"}, {"terminal wrap", 190, 24, "3."},
		{"subhead", 53, 11, ""}, {"prior list", 53, 7, "1."}, {"following colon", 53, 12, "After"}, {"section end", 195, 33, "1."}, {"checklist title", 199, 51, "•"}, {"previous id", 199, 52, "9.7"}, {"previous suffix", 199, 53, "Elm"}, {"omission title", 199, 55, "•"}, {"mark", 199, 56, "X"}, {"omission suffix", 199, 57, "Elm"}, {"section", 200, 3, "11"}, {"appendix id", 215, 25, "Elm"}, {"appendix mark", 215, 25, "X"},
		{"opener tokens", 216, 0, "layout"}, {"header tokens", 217, 0, "Other"}, {"description start", 220, 2, "1."}, {"date", 220, 3, "Jun"}, {"version cell", 220, 3, "Elm"}, {"last description", 220, 4, "•"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := cisDatabaseRegions()
			lines := pages[tc.page-1]
			idx := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == tc.layout })
			if idx < 0 {
				t.Fatal("missing fixture position")
			}
			l := &lines[idx]
			switch tc.replacement {
			case "":
				l.kind = cisTableRow
			case "layout":
				l.layout.raw = strings.Replace(l.layout.raw, " ", "", 1)
			default:
				j := 0
				switch tc.name {
				case "assessment", "following colon", "slot", "split mark", "mark", "omission suffix", "appendix mark", "version cell":
					j = len(l.words) - 1
				}
				l.words[j].Text = tc.replacement
				var tokens []string
				for _, w := range l.words {
					tokens = append(tokens, w.Text)
				}
				l.text = strings.Join(tokens, " ")
				l.layout.raw = l.text
				if l.layout.second != nil {
					split := len(tokens) - 2
					l.layout.raw = strings.Join(tokens[:split], " ")
					l.layout.second.raw = strings.Join(tokens[split:], " ")
				}
			}
			if err := cisAzureDatabase201().checkRegions(pages, cisDatabaseRawPages(pages)); (err == nil) != (tc.name == "renumber") {
				t.Errorf("unexpected marker or token result: %v", err)
			}
		})
	}
}

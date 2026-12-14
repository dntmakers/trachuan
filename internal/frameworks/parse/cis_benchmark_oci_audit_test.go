package parse

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_OCIAuditRejects(t *testing.T) {
	nodes, err := cisBenchmarkPagesResolved(cisOCIFixture(), cisOCIFoundations312SHA, cisOCIGridFixture())
	if err != nil || len(nodes) != 7 {
		t.Fatalf("intact audit fixture rejected: %v", err)
	}
	for _, change := range []string{
		"missing", "duplicate", "page", "layout line", "block", "extra line", "joined", "previous block", "previous line", "previous style", "following block", "following line", "following style",
		"blank before", "extra blank", "blank after", "indent", "double space", "trailing space", "disagreement", "not label", "known label", "other unknown",
		"first short", "second short", "initial lower", "inner upper", "non ASCII", "missing colon", "extra colon", "extra word", "split words",
		"first left", "first top", "first right", "first bottom", "second left", "second top", "second right", "second bottom",
		"previous opening", "current opening", "next opening", "checklist order", "wrong field", "next field", "controls page", "incomplete table",
	} {
		t.Run(change, func(t *testing.T) {
			in := cisOCIFixture()
			page := &in.BBox[72]
			blocks := page.Blocks
			w := blocks[18].Lines[0].Words
			layout := &in.Layout[72]
			replace := func(from, to string) { *layout = strings.Replace(*layout, from, to, 1) }
			move := func(a, b int) {
				left, right := in.BBox[a-1].Blocks, in.BBox[b-1].Blocks
				left[len(left)-1], right[len(right)-1] = right[len(right)-1], left[len(left)-1]
				in.BBox[a-1].Blocks, in.BBox[b-1].Blocks = right, left
				x, _, _ := strings.Cut(in.Layout[a-1], "\nPage ")
				y, _, _ := strings.Cut(in.Layout[b-1], "\nPage ")
				in.Layout[a-1], in.Layout[b-1] = y+"\nPage "+strconv.Itoa(a-1), x+"\nPage "+strconv.Itoa(b-1)
			}
			switch change {
			case "missing":
				page.Blocks = slices.Delete(blocks, 18, 19)
				replace("Paper Clock:\n", "")
			case "duplicate":
				footer := in.BBox[73].Blocks[len(in.BBox[73].Blocks)-1]
				in.BBox[73].Blocks = append(slices.Clone(blocks[:len(blocks)-1]), footer)
				in.Layout[73] = strings.Replace(*layout, "Page 72", "Page 73", 1)
			case "page":
				move(73, 74)
			case "layout line":
				*layout = "\n" + *layout
			case "block", "previous block", "following block":
				j := map[string]int{"block": 18, "previous block": 17, "following block": 19}[change]
				blocks[0], blocks[j] = blocks[j], blocks[0]
			case "extra line":
				blocks[18].Lines = append(blocks[18].Lines, blocks[0].Lines...)
				blocks[0].Lines = nil
			case "joined":
				page.Blocks = append(blocks, pdftext.Block{Lines: []pdftext.Line{{Words: w[1:]}}})
				page.Blocks[18].Lines[0].Words = w[:1]
			case "previous line":
				blocks[17].Lines[0], blocks[17].Lines[1] = blocks[17].Lines[1], blocks[17].Lines[0]
			case "previous style":
				blocks[17].Lines[1].Words[0].YMax = "633"
			case "following line":
				blocks[19].Lines = append(blocks[0].Lines, blocks[19].Lines...)
				blocks[0].Lines = nil
			case "following style":
				blocks[19].Lines[0].Words = []pdftext.Word{{XMin: "83.424", XMax: "105.024", YMin: "676", YMax: "685.189", Text: "read"}}
				replace("Fold twice.", "read")
			case "blank before":
				replace("\n\nPaper Clock:", "\nPaper Clock:")
				*layout = "\n" + *layout
			case "extra blank":
				replace("\nPaper Clock:", "\n\nPaper Clock:")
				*layout = (*layout)[1:]
			case "blank after":
				replace("Clock:\n", "Clock:\n\n")
			case "indent", "double space", "trailing space", "disagreement":
				replace("Paper Clock:", map[string]string{"indent": " Paper Clock:", "double space": "Paper  Clock:", "trailing space": "Paper Clock: ", "disagreement": "Other Clock:"}[change])
			case "not label":
				w[1].XMax = "148.715"
			case "other unknown":
				blocks[0].Lines[0].Words[0].XMax = "106.644"
				blocks[0].Lines[0].Words[0].Text = "Other:"
				replace("Notes.", "Other:")
			case "extra word":
				blocks[18].Lines[0].Words = append(w[:1:1], pdftext.Word{XMin: "107", XMax: "108", YMin: "652.36", YMax: "665.74", Text: "a"}, w[1])
				replace("Paper Clock:", "Paper a Clock:")
			case "split words":
				w[0].Text, w[1].Text = "Paper ", "Clock:"
			case "first left", "first top", "first right", "first bottom", "second left", "second top", "second right", "second bottom":
				which, edge, _ := strings.Cut(change, " ")
				word := &w[0]
				if which == "second" {
					word = &w[1]
				}
				v := map[string]*string{"left": &word.XMin, "right": &word.XMax, "top": &word.YMin, "bottom": &word.YMax}[edge]
				value, _ := strconv.ParseFloat(*v, 64)
				*v = strconv.FormatFloat(math.Nextafter(value, math.Inf(1)), 'f', -1, 64)
			case "previous opening":
				move(68, 69)
			case "current opening":
				move(72, 71)
			case "next opening":
				move(77, 78)
			case "checklist order":
				in.BBox[208].Blocks[7].Lines[0].Words[0].Text = "2.3"
				in.Layout[208] = strings.Replace(in.Layout[208], "2.2", "2.3", 1)
			case "wrong field":
				in.BBox[71].Blocks[7].Lines[0].Words[0].Text = "Impact:"
				in.Layout[71] = strings.Replace(in.Layout[71], "Audit:", "Impact:", 1)
			case "next field":
				move(74, 75)
			case "controls page":
				move(75, 76)
			case "incomplete table":
				in.BBox[75].Blocks[2].Lines[0].Words[0].Text = "Partial"
				in.Layout[75] = strings.Replace(in.Layout[75], "     Controls", "     Partial", 1)
			default:
				value := map[string]string{"first short": "Fold Clock:", "second short": "Paper Fold:", "initial lower": "paper Clock:", "inner upper": "Paper ClOck:", "non ASCII": "Páper Clock:", "missing colon": "Paper Clock", "extra colon": "Paper Clock::", "known label": "CIS Controls:"}[change]
				w[0].Text, w[1].Text, _ = strings.Cut(value, " ")
				replace("Paper Clock:", value)
			}
			if nodes, err := cisBenchmarkPagesResolved(in, cisOCIFoundations312SHA, cisOCIGridFixture()); err == nil || nodes != nil || strings.Contains(err.Error(), "Paper") {
				t.Fatal("invalid witness accepted or disclosed")
			}
		})
	}
}

func TestCISBenchmark_OCIAuditInventory(t *testing.T) {
	in := cisOCIFixture()
	p := cisOCIFoundations312()
	for _, sha := range []string{cisGCPFoundation501SHA, cisAWSFoundations710SHA, cisFixtureDigest} {
		if nodes, err := cisBenchmarkPages(in, sha, p); err == nil || nodes != nil {
			t.Fatal("OCI witness accepted with a different fingerprint")
		}
	}
	other := p
	other.text.oci = false
	if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, other); err == nil || nodes != nil {
		t.Fatal("unbound geometry acquired the exception")
	}
	r := p.regions
	pages, err := p.text.documentPages(in, 1, p.geometry, r.main, r.summary, p.main)
	if err != nil {
		t.Fatal(err)
	}
	headings, err := cisWalkPrepared(p.geometry, p.main, &p.text, pages[r.main-1:r.summary-1])
	if err != nil || !cisOCIAuditInventory(headings) {
		t.Fatal("invalid synthetic inventory")
	}
	for _, i := range []int{3, 4, 5} {
		for _, change := range []string{"citation", "assessment", "opening"} {
			altered := slices.Clone(headings)
			switch change {
			case "citation":
				altered[i].ID = "9.1"
			case "assessment":
				altered[i].Profile = false
			case "opening":
				altered[i].Page++
			}
			if cisOCIAuditInventory(altered) {
				t.Fatalf("accepted changed %s at %d", change, i)
			}
		}
	}
	if cisOCIAuditInventory(slices.Concat(headings, headings)) || cisOCIAuditInventory(headings[:5]) || cisOCIAuditInventory(headings[4:]) {
		t.Fatal("accepted a repeated or unbounded witness")
	}
	for _, change := range []string{"owner", "next field", "next page", "table label", "table page", "table start", "table end", "absent"} {
		altered := slices.Clone(headings)
		lines := slices.Clone(altered[4].lines)
		altered[4].lines = lines
		for i := range lines {
			l := &lines[i]
			switch {
			case change == "owner" && l.label == "Audit:":
				l.label = "Description:"
			case change == "next field" && l.label == "Remediation:":
				l.label = "Impact:"
			case change == "next page" && l.label == "Remediation:":
				l.page++
			case change == "table label" && l.label == "CIS Controls:":
				l.label = "References:"
			case change == "table page" && l.label == "CIS Controls:":
				l.page--
			case change == "table start" && l.role == cisHeader:
				l.role = cisRowCell
			case change == "table end" && i == len(lines)-1:
				l.page++
			case change == "absent" && l.ociAudit:
				l.ociAudit = false
			}
		}
		if cisOCIAuditInventory(altered) {
			t.Fatalf("accepted changed %s", change)
		}
	}
}

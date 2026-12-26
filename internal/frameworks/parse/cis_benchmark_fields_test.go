package parse

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

const cisFixtureBodyText = `Assessment Status:
Manual

Profile Applicability:
• Level 1
• Level 2

Description:
An invented time-piece.

Unwind.

Rationale:
For reading.

Impact:
None.

Audit:
Observe.

  show   dial \
Audit:

  end

Remediation:
Turn clockwise.

Default Value:
Still.

References:
1. Blue
2. Green

Additional Information:
Read twice.

CIS Controls:
Controls
                Control      IG 1  IG 2  IG 3
Version

          Round
  v8      blue               X           X
          dial`

func TestCISBenchmark_Fields(t *testing.T) {
	for mask := range 8 {
		in := cisFixtureFields()
		want := cisFixtureBodyText
		for i, field := range []struct {
			page, block int
			value       string
		}{
			{0, 9, "Impact:\nNone."}, {1, 8, "Additional Information:\nRead twice."}, {1, 4, "Default Value:\nStill."},
		} {
			if mask&(1<<i) != 0 {
				continue
			}
			p := &in.BBox[field.page]
			p.Blocks = slices.Delete(p.Blocks, field.block, field.block+2)
			in.Layout[field.page] = strings.Replace(in.Layout[field.page], "  "+strings.ReplaceAll(field.value, "\n", "\n  ")+"\n", "", 1)
			want = strings.Replace(want, field.value+"\n\n", "", 1)
		}
		headings, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
		if err != nil {
			t.Fatalf("mask %d: %v", mask, err)
		}
		nodes, err := cisBenchmarkInventory([]cisChecklistRow{{Page: 4, ID: "1", Title: "Clock", Assessment: "Manual"}}, headings, cisFixtureDigest, cisExceptions{}, false)
		expected := []Node{{Citation: "1", CitationNorm: "1", Parent: -1, Kind: "recommendation", PublisherTitle: "Round clock", Body: want, Status: "active"}}
		if err != nil || !reflect.DeepEqual(cisWithoutBlocks(t, nodes), expected) {
			t.Errorf("mask %d: got %#v, %v", mask, nodes, err)
		}
	}
}

func cisChangeText(in *PDFInputs, page, block int, old, newText string) {
	b := &in.BBox[page].Blocks[block]
	for i, l := range b.Lines {
		var words []string
		for _, w := range l.Words {
			words = append(words, w.Text)
		}
		if strings.Join(words, " ") == old {
			line := cisFixtureBlock(30, 20, 10, newText).Lines[0]
			for j := range line.Words {
				line.Words[j].YMin = l.Words[0].YMin
				line.Words[j].YMax = l.Words[0].YMax
			}
			b.Lines[i] = line
		}
	}
	in.Layout[page] = strings.Replace(in.Layout[page], old, newText, 1)
}

func TestCISBenchmark_FieldsRejects(t *testing.T) {
	for _, tc := range []struct {
		name             string
		page, index      int
		old, replacement string
	}{
		{"unexplained label", 0, 7, "Rationale:", "HiddenSentinel:"},
		{"repeated label", 0, 9, "Impact:", "Description:"},
		{"reordered label", 0, 9, "Impact:", "Default Value:"},
		{"unsupported level", 0, 3, "• Level 1", "• Level 3"},
		{"missing bullet", 0, 3, "• Level 1", "Level 1"},
		{"repeated bullet", 0, 3, "• Level 1", "• Level 2"},
		{"empty required", 0, 8, "For reading.", "Default Value:"},
		{"empty optional", 0, 10, "None.", "Audit:"},
		{"invalid required label", 1, 6, "References:", "References"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			cisChangeText(&in, tc.page, tc.index, tc.old, tc.replacement)
			cisWantFieldFailure(t, in)
		})
	}
	for _, tc := range []struct {
		name        string
		page, block int
		line        string
	}{
		{"missing description", 0, 4, "  Description:"}, {"missing rationale", 0, 7, "  Rationale:"}, {"missing audit", 0, 11, "  Audit:"},
		{"missing remediation", 1, 2, "  Remediation:"}, {"missing references", 1, 6, "  References:"}, {"missing controls", 1, 10, "  CIS Controls:"},
		{"empty impact", 0, 10, "  None."}, {"empty rationale", 0, 8, "  For reading."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			p := &in.BBox[tc.page]
			p.Blocks = slices.Delete(p.Blocks, tc.block, tc.block+1)
			in.Layout[tc.page] = strings.Replace(in.Layout[tc.page], tc.line+"\n", "", 1)
			cisWantFieldFailure(t, in)
		})
	}
}

func cisWantFieldFailure(t *testing.T, in PDFInputs) {
	t.Helper()
	got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err == nil || got != nil || strings.Contains(err.Error(), "HiddenSentinel") {
		t.Fatalf("expected private rejection, got %d, %v", len(got), err)
	}
}

func TestCISBenchmark_TableContinuation(t *testing.T) {
	in := cisFixtureFields()
	in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureTable(20)...))
	in.Layout = append(in.Layout, cisFixtureTableLayout+"\n  Page 3")
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil || len(h) != 1 || h[0].Body != cisFixtureBodyText+"\n          Round\n  v8      blue               X           X\n          dial" {
		t.Errorf("repeated header or lost row, %v", err)
	}
	in.BBox[2].Blocks[2] = cisFixtureBlock(305, 26, 10, "IG 1")
	cisWantFieldFailure(t, in)
}

func TestCISBenchmark_CrossPageRow(t *testing.T) {
	in := cisFixtureFields()
	p := &in.BBox[1]
	p.Blocks = slices.Insert(p.Blocks, len(p.Blocks)-1, cisFixtureBlock(125, 605, 10, "New"))
	in.Layout[1] = strings.Replace(in.Layout[1], "       Page 2", "            New\n       Page 2", 1)
	in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureBlock(45, 20, 10, "v7"), cisFixtureBlock(150, 20, 10, "row"), cisFixtureBlock(365, 20, 10, "X")))
	in.Layout = append(in.Layout, "    v7      row                    X\n  Page 3")
	f := cisFixtureText()
	f.mapping.bottom = cisBand{610, 620}
	f.mapping.continuation = cisBand{20, 25}
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
	if err != nil || len(h) != 1 || h[0].Body != cisFixtureBodyText+"\n          New\n  v7      row                    X" {
		t.Fatalf("lost split row, %v", err)
	}
	cisWantFieldFailure(t, in)
	in.BBox[2].Blocks[1] = cisFixtureBlock(150, 21, 10, "row")
	f.mapping.continuation = cisBand{20, 20}
	if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err != nil || len(got) != 1 || got[0].Body != h[0].Body {
		t.Fatalf("lost continuation at upper edge: %v", err)
	}
	in.BBox[1].Blocks = append(in.BBox[1].Blocks, cisFixtureBlock(365, 605, 10, "X"))
	in.Layout[1] = strings.Replace(in.Layout[1], "            New", "            New                    X", 1)
	if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err == nil || got != nil {
		t.Fatal("accepted two owners for a split IG cell")
	}
}

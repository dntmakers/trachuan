package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

const cisFieldPinError = "invalid benchmark field inventory"

func cisTestFieldHash(masks ...uint32) string {
	var b []byte
	for i, mask := range masks {
		b = binary.BigEndian.AppendUint32(b, uint32(i))
		b = binary.BigEndian.AppendUint32(b, mask)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func cisDropField(in *PDFInputs, page int, label string) {
	p := &in.BBox[page]
	at := slices.IndexFunc(p.Blocks, func(b pdftext.Block) bool { return b.Lines[0].Words[0].Text == strings.Fields(label)[0] })
	end := at + 1
	for !strings.HasSuffix(p.Blocks[end].Lines[0].Words[len(p.Blocks[end].Lines[0].Words)-1].Text, ":") {
		end++
	}
	p.Blocks = slices.Delete(p.Blocks, at, end)
	head, tail, _ := strings.Cut(in.Layout[page], "  "+label+"\n")
	lines := strings.SplitAfter(tail, "\n")
	for !strings.HasSuffix(lines[0], ":\n") {
		lines = lines[1:]
	}
	in.Layout[page] = head + strings.Join(lines, "")
}

func TestCISBenchmark_FieldInventory(t *testing.T) {
	const all, noReferences = 1<<10 - 1, 1<<10 - 1 - 1<<7
	for _, tc := range []struct {
		name, pin, fails string
		change           func(*PDFInputs)
	}{
		{"omission", cisTestFieldHash(noReferences), "", func(*PDFInputs) {}},
		{"no pin", "", "unexpected benchmark field", func(*PDFInputs) {}},
		{"another required label lost", cisTestFieldHash(noReferences), cisFieldPinError, func(in *PDFInputs) { cisDropField(in, 9, "Remediation:") }},
		{"optional label lost", cisTestFieldHash(noReferences), cisFieldPinError, func(in *PDFInputs) { cisDropField(in, 9, "Default Value:") }},
		{"two labels omitted", cisTestFieldHash(noReferences &^ (1 << 5)), "", func(in *PDFInputs) { cisDropField(in, 9, "Remediation:") }},
		{"other edition", cisTestFieldHash(noReferences, 0), cisFieldPinError, func(*PDFInputs) {}},
		{"repeated label", cisTestFieldHash(noReferences), "unexpected benchmark field", func(in *PDFInputs) { cisChangeText(in, 9, 4, "Default Value:", "Remediation:") }},
		{"reordered label", cisTestFieldHash(noReferences), "unexpected benchmark field", func(in *PDFInputs) { cisChangeText(in, 9, 4, "Default Value:", "Impact:") }},
		{"empty label", cisTestFieldHash(noReferences), "empty benchmark field", func(in *PDFInputs) {
			in.BBox[9].Blocks = slices.Delete(in.BBox[9].Blocks, 5, 6)
			in.Layout[9] = strings.Replace(in.Layout[9], "  Still.\n", "", 1)
		}},
		{"missing first label", cisTestFieldHash(noReferences &^ 1), "missing benchmark profile", func(in *PDFInputs) { cisDropField(in, 8, "Profile Applicability:") }},
		{"missing last label", cisTestFieldHash(noReferences &^ (1 << 9)), "missing benchmark field", func(in *PDFInputs) {
			cisChangeText(in, 9, 8, "CIS Controls:", "Extra words")
			in.BBox[9].Blocks = slices.Delete(in.BBox[9].Blocks, 9, len(in.BBox[9].Blocks)-1)
			in.Layout[9] = strings.Replace(in.Layout[9], cisFixtureTableLayout, "", 1)
		}},
		{"no middle label", cisTestFieldHash(1 | 1<<9), "missing benchmark field", func(in *PDFInputs) {
			for _, label := range []string{"Description:", "Rationale:", "Impact:"} {
				cisDropField(in, 8, label)
			}
			cisDropField(in, 9, "Additional Information:")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			cisDropField(&in, 9, "References:")
			tc.change(&in)
			if tc.name == "no middle label" {
				cisFieldsOnlyEnds(t, tc.pin)
				return
			}
			p.text.fieldSHA = tc.pin
			nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
			if tc.fails == "" {
				if err != nil || len(nodes) != 1 || strings.Contains(nodes[0].Body, "References") || !strings.Contains(nodes[0].Body, "Still.\n\nAdditional Information:\nRead twice.\n\nCIS Controls:\n") {
					t.Fatalf("pinned omission rejected: %v", err)
				}
				return
			}
			if err == nil || nodes != nil || err.Error() != tc.fails {
				t.Fatalf("wrong result: %v", err)
			}
		})
	}
	t.Run("extra pin", func(t *testing.T) {
		in, p := cisFixtureDocument()
		p.text.fieldSHA = cisTestFieldHash(all)
		if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != cisFieldPinError {
			t.Fatalf("accepted a pin without an omission: %v", err)
		}
	})
}

func cisFieldsOnlyEnds(t *testing.T, pin string) {
	t.Helper()
	f := cisFixtureText()
	f.fieldSHA = pin
	in := cisFixtureFields()
	headings, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
	if err != nil {
		t.Fatal(err)
	}
	h := headings[0]
	last := slices.IndexFunc(h.lines, func(l cisLine) bool { return l.label == "CIS Controls:" })
	second := slices.IndexFunc(h.lines, func(l cisLine) bool { return l.label == "Description:" })
	headless := h
	headless.lines = h.lines[second:]
	if body, err := f.fields(headless, cisFixtureMain(), false); err == nil || body != "" || err.Error() != "unexpected benchmark field" {
		t.Fatalf("accepted a recommendation without its first label: %v", err)
	}
	for name, tc := range map[string]struct {
		lines []cisLine
		fails string
	}{
		"missing":  {h.lines[:last], "missing benchmark field"},
		"replaced": {append(slices.Clone(h.lines[:last]), h.lines[second:second+2]...), "unexpected benchmark field"},
	} {
		tail := h
		tail.lines = tc.lines
		if body, err := f.fields(tail, cisFixtureMain(), false); err == nil || body != "" || err.Error() != tc.fails {
			t.Fatalf("accepted a recommendation with its last label %s: %v", name, err)
		}
	}
	h.lines = append(slices.Clone(h.lines[:second]), h.lines[last:]...)
	if body, err := f.fields(h, cisFixtureMain(), false); err == nil || body != "" || err.Error() != "missing benchmark field" {
		t.Fatalf("accepted a recommendation without a middle label: %v", err)
	}
}

func TestCISBenchmark_FieldInventoryNodes(t *testing.T) {
	heading := func(indexes ...int) cisBodyHeading {
		h := cisBodyHeading{Profile: len(indexes) > 0}
		if h.Profile {
			h.Assessment = "Manual"
		}
		for _, i := range indexes {
			h.lines = append(h.lines, cisLine{cisOwnership: cisOwnership{kind: cisLabel, label: cisFields()[i].label}}, cisLine{})
		}
		return h
	}
	full := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	short := []int{0, 1, 2, 4, 5, 9}
	const allMask, shortMask = 1<<10 - 1, 1 | 1<<1 | 1<<2 | 1<<4 | 1<<5 | 1<<9
	pin := cisTestFieldHash(0, shortMask, allMask)
	for _, tc := range []struct {
		name  string
		heads []cisBodyHeading
		ok    bool
	}{
		{"valid", []cisBodyHeading{heading(), heading(short...), heading(full...)}, true},
		{"adjacent", []cisBodyHeading{heading(), heading(full...), heading(short...)}, false},
		{"ordinal shift", []cisBodyHeading{heading(), heading(), heading(short...), heading(full...)}, false},
		{"missing node", []cisBodyHeading{heading(), heading(short...)}, false},
		{"section with a label", []cisBodyHeading{{lines: heading(1).lines}, heading(short...), heading(full...)}, false},
		{"repeated", []cisBodyHeading{heading(), heading(0, 1, 1, 2, 4, 5, 9), heading(full...)}, false},
		{"unknown", []cisBodyHeading{heading(), {Profile: true, Assessment: "Manual", lines: append(heading(short...).lines, cisLine{cisOwnership: cisOwnership{kind: cisLabel, label: "Other:"}})}, heading(full...)}, false},
		{"empty", nil, false},
	} {
		if got := cisFieldInventory(tc.heads, pin); got != tc.ok {
			t.Errorf("%s: got %t", tc.name, got)
		}
	}
	if cisFieldInventory([]cisBodyHeading{heading(0, 1, 2, 4, 5, 7, 9)}, cisTestFieldHash(shortMask|1<<7)) {
		t.Error("accepted optional omissions as a witness")
	}
}

func TestCISBenchmark_FieldInventoryPin(t *testing.T) {
	valid := cisTestFieldHash(1)
	for name, pin := range map[string]string{"short": valid[1:], "long": valid + "0", "upper": strings.Repeat("A", 64), "other": strings.Repeat("g", 64)} {
		t.Run(name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			in.Layout[0] = "InventedPrivateSentinel"
			p.text.fieldSHA = pin
			if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != cisFieldPinError {
				t.Fatalf("malformed pin reached the pages: %v", err)
			}
		})
	}
	for name, profile := range map[string]cisProfile{"Foundations omission": cisAzureFoundations700(), "Database omission": cisAzureDatabase201()} {
		t.Run(name, func(t *testing.T) {
			profile.text.fieldSHA = valid
			if err := profile.geometry.validate(&profile.main, &profile.text, &profile.summary, &profile.regions); err == nil || err.Error() != cisFieldPinError {
				t.Fatalf("combined two omission rules: %v", err)
			}
		})
	}
}

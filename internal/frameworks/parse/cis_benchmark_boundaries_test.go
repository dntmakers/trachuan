package parse

import (
	"slices"
	"strings"
	"testing"
)

func TestCISBenchmark_HeadingOwnership(t *testing.T) {
	t.Run("aligned title fragments", func(t *testing.T) {
		in := cisFixtureFields()
		b := &in.BBox[0].Blocks[1]
		b.Lines[0].Words = b.Lines[0].Words[:1]
		in.BBox[0].Blocks = append(in.BBox[0].Blocks, cisFixtureBlock(50, 50, 14, "Round"))
		h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
		if err != nil || len(h) != 1 || h[0].Title != "Round clock" {
			t.Fatalf("lost title fragment, %v", err)
		}
	})
	t.Run("short citation", func(t *testing.T) {
		in := cisFixtureFields()
		in.BBox[0].Blocks[1].Lines[0].Words[0].YMin = "57"
		cisWantFieldFailure(t, in)
	})
	t.Run("invalid wrap height", func(t *testing.T) {
		in := cisFixtureFields()
		in.BBox[0].Blocks[1].Lines[1].Words[0].YMin = "72"
		cisWantFieldFailure(t, in)
	})
}

func TestCISBenchmark_ParagraphContinuations(t *testing.T) {
	in := cisFixtureFields()
	in.BBox[0].Blocks[5] = cisFixtureBlock(30, 170, 10, "An invented", "example:")
	in.Layout[0] = strings.Replace(in.Layout[0], "time-piece.", "example:", 1)
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil || len(h) != 1 || h[0].Body != strings.Replace(cisFixtureBodyText, "time-piece.", "example:", 1) {
		t.Errorf("lost colon in paragraph, %v", err)
	}
	in = cisFixtureFields()
	in.BBox[1].Blocks[7] = cisFixtureBlock(30, 160, 10, "1. Blue", "Audit:")
	in.Layout[1] = strings.Replace(in.Layout[1], "2. Green", "Audit:", 1)
	h, err = cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil || len(h) != 1 || h[0].Body != strings.Replace(cisFixtureBodyText, "Blue\n2. Green", "Blue Audit:", 1) {
		t.Errorf("lost list continuation, %v", err)
	}
}

func TestCISBenchmark_ProfileLookalike(t *testing.T) {
	in := cisFixtureFields()
	in.BBox[1].Blocks[7] = cisFixtureBlock(30, 160, 10, "1. Blue", "Profile Applicability:")
	in.Layout[1] = strings.Replace(in.Layout[1], "2. Green", "Profile Applicability:", 1)
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil || len(h) != 1 || h[0].Body != strings.Replace(cisFixtureBodyText, "Blue\n2. Green", "Blue Profile Applicability:", 1) {
		t.Errorf("lost list continuation, %v", err)
	}
}

func TestCISBenchmark_TextTolerance(t *testing.T) {
	in := cisFixtureFields()
	in.BBox[0].Blocks[5].Lines[1].Words[0].YMin = "179.75"
	in.BBox[0].Blocks[5].Lines[1].Words[0].YMax = "189.75"
	g := cisFixtureGeometry()
	g.lineOverlap = 0.25
	h, err := cisReadFields(in, 2, g, cisFixtureMain(), cisFixtureText())
	if err != nil || len(h) != 1 || h[0].Body != cisFixtureBodyText {
		t.Fatalf("rejected measured tolerance: %v", err)
	}
	in.BBox[0].Blocks[5].Lines[1].Words[0].YMin = "179.74"
	if _, err = cisReadFields(in, 2, g, cisFixtureMain(), cisFixtureText()); err == nil {
		t.Fatal("accepted overlap beyond tolerance")
	}
}

func TestCISBenchmark_LabelStyle(t *testing.T) {
	in := cisFixtureFields()
	in.BBox[0].Blocks[6] = cisFixtureBlock(30, 210, 10, "A very long sentence ending in a colon:")
	in.Layout[0] = strings.Replace(in.Layout[0], "Unwind.", "A very long sentence ending in a colon:", 1)
	m := cisFixtureMain()
	m.labelWidths = cisBandSet{count: 1, slots: [10]cisBand{{20, 100}}}
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), m, cisFixtureText())
	if err != nil || len(h) != 1 || !strings.Contains(h[0].Body, "sentence ending in a colon:") {
		t.Fatalf("rejected prose outside label width: %v", err)
	}
}

func TestCISBenchmark_MappingCells(t *testing.T) {
	t.Run("two independent mark baselines", func(t *testing.T) {
		in := cisFixtureFields()
		in.BBox[1].Blocks[18] = cisFixtureBlock(315, 290, 10, "X")
		in.Layout[1] = strings.Replace(in.Layout[1], "    v8      blue               X           X", "                               X\n    v8      blue                           X", 1)
		f := cisFixtureText()
		f.baseline = 0.99
		h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
		if err != nil || len(h) != 1 || !strings.Contains(h[0].Body, "X\n  v8      blue                           X") {
			t.Errorf("mark within control span lost, %v", err)
		}
	})
	t.Run("header drift", func(t *testing.T) {
		in := cisFixtureFields()
		p := &in.BBox[1]
		p.Blocks[15] = cisFixtureBlock(415, 265, 10, "IG 3")
		in.Layout[1] = strings.Replace(in.Layout[1], "IG 2  IG 3\n  Version", "IG 2\n  Version\n                                        IG 3", 1)
		cisWantFieldFailure(t, in)
	})
	t.Run("impostor repeated header", func(t *testing.T) {
		in := cisFixtureFields()
		p := &in.BBox[1]
		p.Blocks = slices.Insert(p.Blocks, len(p.Blocks)-1, cisFixtureTable(350)...)
		in.Layout[1] = strings.Replace(in.Layout[1], "       Page 2", cisFixtureTableLayout+"\n       Page 2", 1)
		cisWantFieldFailure(t, in)
	})
}

package parse

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AWSDatabase(t *testing.T) {
	s := cisAWSDatabaseShort()
	nodes := s.check(t, "")
	want := "Assessment Status:\nManual\n\nProfile Applicability:\n• Level 1\n\nDescription:\nA dial.\n\nRationale:\nRead time.\n\nImpact:\nNone seen.\n\nAudit:\nLook.\n\n  read\n        show\n\nRemediation:\nTurn.\n\nDefault Value:\nStill.\n\nReferences:\nAtlas.\n\nAdditional Information:\nRead twice.\n\nCIS Controls:\n     Controls\n                Control      IG 1  IG 2  IG 3\n     Version\n     v8         Blue                       ●"
	for i, w := range []struct {
		id, kind, title, body string
		parent                int
	}{
		{"1", "section", "Stands", "Quiet notes.", -1}, {"2", "section", "Stands", "", -1}, {"2.1", "section", "Stands", "", 1},
		{"2.2", "recommendation", "Paper dial", want, 1},
	} {
		if n := nodes[i]; n.Citation != w.id || n.Kind != w.kind || n.PublisherTitle != w.title || n.Body != w.body || n.Parent != w.parent {
			t.Errorf("wrong node %d", i)
		}
	}
	s.checklistWords("dial")[0].Text = "Dial"
	page := s.profile.regions.summary + 1
	s.in.Layout[page] = strings.Replace(s.in.Layout[page], "dial", "Dial", 1)
	s.check(t, "benchmark title mismatch")
}

func TestCISBenchmark_AWSDatabaseEmptySections(t *testing.T) {
	s := cisAWSDatabaseShort()
	nodes := s.check(t, "")
	if nodes[1].Body != "" || nodes[2].Body != "" || nodes[1].Kind != "section" || nodes[2].Kind != "section" || nodes[2].Parent != 1 {
		t.Fatal("wrong empty section")
	}
	page := s.profile.regions.main + 1
	s.in.BBox[page].Blocks = append([]pdftext.Block{s.in.BBox[page].Blocks[0], cisAWSDatabaseCell(72.024, 135, 90, 103, "Blue notes.")}, s.in.BBox[page].Blocks[1:]...)
	s.in.Layout[page] = strings.Replace(s.in.Layout[page], "Stands\n", "Stands\nBlue notes.\n", 1)
	if nodes = s.check(t, ""); nodes[1].Body != "" || nodes[2].Body != "Blue notes." {
		t.Error("text moved to another section")
	}
	s = cisAWSDatabaseShort()
	s.in.BBox[page].Blocks = append([]pdftext.Block{s.in.BBox[page].Blocks[0], cisAWSDatabaseCell(72.024, 142.128, 90, 103, "Description:")}, s.in.BBox[page].Blocks[1:]...)
	s.in.Layout[page] = strings.Replace(s.in.Layout[page], "Stands\n", "Stands\nDescription:\n", 1)
	s.check(t, "orphan benchmark label")
}

func TestCISBenchmark_AWSDatabaseProfile(t *testing.T) {
	const sha = "479db2cd71b9a61a30e403ca1f9e02a814e8e0a08d8611aa3b00f8c69cca707c"
	want := cisBenchmarkSpec{id: "cisbenchawsdatabase-v2-1-1-pdf", sha: sha, code: "cisbenchawsdatabase", version: "v2.1.1", revision: "1"}
	p := cisAWSDatabase211()
	if cisAWSDatabase211SHA != sha {
		t.Error("wrong source digest")
	}
	if p.pins() != (cisPins{fieldPresence: true, headerBands: true, historyLimit: true, labelLines: true}) || !p.titleTokens {
		t.Error("wrong pins or title-token setting")
	}
	f := p.text
	if f.aws || f.oci || f.azure || f.aiml || f.compute || f.database || f.storage || f.mapping.singleTolerance != 0 || !f.mapping.pageLocal || !p.summary.pageLocal || f.tables.count != 0 || len(p.exceptions.gaps)+len(p.exceptions.omissions) != 0 {
		t.Error("profile selects another edition's rule")
	}
	if p.gridSHA != "0e3db98dce54df7c5d8c00a7f4f4f9e377cbca803a40c60b5ba7e8757c71d2c8" || f.fieldSHA != "a59ae6f3a2e633ec8ce75e205fe837d38769d59986178b43fb4a1df33d9ea165" {
		t.Error("wrong structural inventory")
	}
	r := p.regions
	if (cisRegions{pages: r.pages, contents: r.contents, overview: r.overview, intro: r.intro, main: r.main, summary: r.summary, appendices: r.appendices, history: r.history}) != cisAWSDatabaseRegions() {
		t.Error("wrong region boundaries")
	}
	if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err != nil {
		t.Fatal(err)
	}
	bound := 0
	for _, spec := range cisKnownBenchmarks() {
		if spec.id != want.id && spec.sha != want.sha && spec.code != want.code {
			if cisBenchmarkProfileMatches(spec.sha, p) {
				t.Errorf("profile accepted under %s", spec.id)
			}
			continue
		}
		if spec.id != want.id || spec.sha != want.sha || spec.code != want.code || spec.version != want.version || spec.revision != want.revision {
			t.Errorf("wrong binding %s %s", spec.id, spec.revision)
		}
		bound++
	}
	if bound != 1 || !cisBenchmarkProfileMatches(sha, p) {
		t.Error("edition is not bound once")
	}
	if cisBenchmarkProfileMatches(cisFixtureDigest, p) {
		t.Error("profile accepted under an unlisted digest")
	}
	s := cisAWSDatabaseShort()
	s.profile.gridSHA = p.gridSHA
	s.check(t, "invalid benchmark literal inventory")
}

package parse

import (
	"strconv"
	"strings"
	"testing"
)

func TestCISBenchmark_AWSStorageFields(t *testing.T) {
	masks := cisAWSStorageMasks()
	in, p := cisAWSStorageFixture(masks)
	nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p)
	if err != nil {
		t.Fatalf("pinned omissions rejected: %v", err)
	}
	cisWantAWSStorage(t, nodes, masks)
	want := func(name, sha string, in PDFInputs, p cisProfile, fails string) {
		t.Helper()
		p.text.fieldSHA = sha
		if nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p); err == nil || nodes != nil || err.Error() != fails {
			t.Errorf("%s: %v", name, err)
		}
	}
	want("no pin", "", in, p, "unexpected benchmark field")
	want("edition pin", cisAWSStorage101().text.fieldSHA, in, p, cisFieldPinError)
	for i := range masks {
		for field := 1; field < cisFieldCount-1; field++ {
			if i == 0 && field == 5 || i == 3 && (field == 4 || field == 5) {
				continue
			}
			changed := masks
			changed[i] ^= 1 << field
			other, profile := cisAWSStorageFixture(changed)
			want("recommendation "+strconv.Itoa(i+1)+" field "+strconv.Itoa(field), p.text.fieldSHA, other, profile, cisFieldPinError)
		}
	}
}

func TestCISBenchmark_AWSStorageLabelAtPageEnd(t *testing.T) {
	masks := cisAWSStorageMasks()
	in, p := cisAWSStorageFixture(masks)
	if !strings.HasSuffix(in.Layout[163], "\nRemediation:\nPage 163") || !strings.HasPrefix(in.Layout[164], "Read six.\n") {
		t.Fatal("fixture lost its label at the page end")
	}
	nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p)
	if err != nil || !strings.Contains(nodes[5].Body, "\n\nRemediation:\nRead six.\n\nReferences:\n") {
		t.Fatalf("field lost its label across a page: %v", err)
	}
	in.Layout[164] = strings.TrimPrefix(in.Layout[164], "Read six.\n")
	in.BBox[164].Blocks = in.BBox[164].Blocks[1:]
	if nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p); err == nil || nodes != nil || err.Error() != "empty benchmark field" {
		t.Fatalf("accepted a label without content: %v", err)
	}
}

func TestCISBenchmark_AWSStorageSubhead(t *testing.T) {
	masks := cisAWSStorageMasks()
	in, p := cisAWSStorageFixture(masks)
	nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p)
	if err != nil {
		t.Fatalf("pinned subhead rejected: %v", err)
	}
	cisWantAWSStorage(t, nodes, masks)
	entry := p.text.subheads[0]
	for _, tc := range []struct {
		name, fails string
		change      func(*cisFieldSubhead)
	}{
		{"owner", cisSubheadError, func(e *cisFieldSubhead) { e.owner-- }},
		{"field", cisSubheadError, func(e *cisFieldSubhead) { e.field++ }},
		{"box", cisSubheadError, func(e *cisFieldSubhead) { e.box.ymin++ }},
		{"word hash", cisSubheadError, func(e *cisFieldSubhead) { e.wordSHA = cisTestWordHash(e.box) }},
		{"label", cisSubheadError, func(e *cisFieldSubhead) { e.previous.kind = cisProse }},
	} {
		changed := entry
		tc.change(&changed)
		p.text.subheads = []cisFieldSubhead{changed}
		if nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p); err == nil || nodes != nil || err.Error() != tc.fails {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	for _, tc := range []struct {
		name, fails string
		heads       []cisFieldSubhead
	}{
		{"no pin", "ambiguous benchmark line style", nil},
		{"edition pin", "ambiguous benchmark line style", cisAWSStorage101().text.subheads},
	} {
		p.text.subheads = tc.heads
		if nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p); err == nil || nodes != nil || err.Error() != tc.fails {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

package chunk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/textparse"
)

type provenanceRecord struct {
	TextSource string                `json:"text_source"`
	Paragraphs []textparse.Paragraph `json:"paragraphs"`
	Provisions []textparse.Provision `json:"provisions"`
}

func writeProvenance(t *testing.T, paragraphs []textparse.Paragraph, provisions []textparse.Provision) string {
	return writeTranscription(t, "html_transcription", paragraphs, provisions)
}

func writeTranscription(t *testing.T, source string, paragraphs []textparse.Paragraph, provisions []textparse.Provision) string {
	t.Helper()
	dir := t.TempDir()
	data, err := json.Marshal(provenanceRecord{TextSource: source, Paragraphs: paragraphs, Provisions: provisions})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "text.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeProvenance(t *testing.T, body string, node Node) ([]textparse.Paragraph, []textparse.Provision, Node, Chunk) {
	t.Helper()
	paragraphs, err := textparse.ParagraphsFromHTML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(paragraphs))
	for i, paragraph := range paragraphs {
		lines[i] = paragraph.Text
	}
	text := strings.Join(lines, "\n")
	node.Text = text
	provision := textparse.Provision{Kind: node.Kind, Text: text, StartOrdinal: paragraphs[0].Ordinal, EndOrdinal: paragraphs[len(paragraphs)-1].Ordinal, NodeID: node.NodeID, Anchor: node.Path}
	chunk := Chunk{Ordinal: 0, NodeID: node.NodeID, Content: text, Spans: []Span{{NodeID: node.NodeID, Start: 0, End: len([]rune(text)), ContentStart: 0, ContentEnd: len([]rune(text)), Role: "body"}}}
	return paragraphs, []textparse.Provision{provision}, node, chunk
}

func splitProvenance(t *testing.T, body string, node Node) ([]textparse.Paragraph, []textparse.Provision, []Node, File, Coverage) {
	t.Helper()
	paragraphs, err := textparse.ParagraphsFromHTML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(paragraphs))
	for i, paragraph := range paragraphs {
		lines[i] = paragraph.Text
	}
	node.Text = strings.Join(lines, "\n")
	provision := textparse.Provision{Kind: node.Kind, Text: node.Text, StartOrdinal: paragraphs[0].Ordinal, EndOrdinal: paragraphs[len(paragraphs)-1].Ordinal, NodeID: node.NodeID, Anchor: node.Path}
	file, coverage, err := Split([]Node{node}, Meta{Key: "vn:synthetic:1"}, Recipe2())
	if err != nil {
		t.Fatal(err)
	}
	return paragraphs, []textparse.Provision{provision}, []Node{node}, file, coverage
}

func coverageFromChunks(chunks []Chunk) Coverage {
	coverage := Coverage{Version: 1, Gaps: []Gap{}, Omissions: []Omission{}, CoveredRanges: []Range{}, WhitespaceRanges: []Range{}}
	for _, c := range chunks {
		for _, span := range c.Spans {
			coverage.CoveredRanges = append(coverage.CoveredRanges, Range{NodeID: span.NodeID, Start: span.Start, End: span.End})
		}
	}
	return coverage
}

func TestProjectLexicalExclusions_SplitArticleLayoutSerializesEmptyV2Array(t *testing.T) {
	paragraphs, provisions, nodes, file, coverage := splitProvenance(t, `<table><tr><td>`+strings.Repeat("article layout paragraph ", 8)+`</td></tr></table>`, Node{NodeID: "article", Kind: "dieu", Path: "dieu-1"})
	dir := writeProvenance(t, paragraphs, provisions)
	projected, err := projectLexicalExclusions(dir, nodes, file.Chunks, coverage)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected) == 0 || projected[0].LexicalExclusions == nil || len(projected[0].LexicalExclusions) != 0 {
		t.Fatalf("projected article exclusions = %+v", projected)
	}
	if _, err = json.Marshal(File{Version: 2, DocumentKey: file.DocumentKey, Chunks: projected}); err != nil {
		t.Fatalf("serialize projected v2 artifact: %v", err)
	}
}

func TestProjectLexicalExclusions_SplitLongTableParagraphAllowsUnmappedSeparators(t *testing.T) {
	paragraphs, provisions, nodes, file, coverage := splitProvenance(t, `<table><tr><td>`+strings.Repeat("điều khoản quan trọng ", 70)+`</td></tr></table>`, Node{NodeID: "neutral", Kind: "other", Path: "doan-1"})
	dir := writeProvenance(t, paragraphs, provisions)
	projected, err := projectLexicalExclusions(dir, nodes, file.Chunks, coverage)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	for _, c := range projected {
		count += len(c.LexicalExclusions)
	}
	if len(projected) < 2 || count == 0 {
		t.Fatalf("chunks=%d exclusions=%d", len(projected), count)
	}
}

func TestProjectLexicalExclusions_SplitRecordedOmissionNeedsNoChunkMapping(t *testing.T) {
	paragraphs, provisions, nodes, file, coverage := splitProvenance(t, `<table><tr><td>short cell</td></tr></table>`, Node{NodeID: "neutral", Kind: "other", Path: "doan-1"})
	if len(file.Chunks) != 0 || len(coverage.Omissions) == 0 {
		t.Fatalf("split chunks=%d omissions=%d", len(file.Chunks), len(coverage.Omissions))
	}
	dir := writeProvenance(t, paragraphs, provisions)
	projected, err := projectLexicalExclusions(dir, nodes, file.Chunks, coverage)
	if err != nil || len(projected) != 0 {
		t.Fatalf("projected omitted table = %+v, %v", projected, err)
	}
}

func TestProjectLexicalExclusions_SplitRejectsTableTextMappedToAnotherIdentity(t *testing.T) {
	paragraphs, provisions, nodes, _, _ := splitProvenance(t, `<table><tr><td>`+strings.Repeat("neutral table phrase ", 8)+`</td></tr></table>`, Node{NodeID: "neutral", Kind: "other", Path: "doan-1"})
	alias := nodes[0]
	alias.NodeID = "alias"
	alias.Path = "doan-2"
	alias.Ordinal = 2
	provisions = append(provisions, textparse.Provision{Kind: alias.Kind, Text: alias.Text, StartOrdinal: paragraphs[0].Ordinal, EndOrdinal: paragraphs[0].Ordinal, NodeID: alias.NodeID, Anchor: alias.Path, Ordinal: alias.Ordinal})
	nodes = append(nodes, alias)
	file, coverage, err := Split(nodes, Meta{Key: "vn:synthetic:1"}, Recipe2())
	if err != nil {
		t.Fatal(err)
	}
	for ci := range file.Chunks {
		for si := range file.Chunks[ci].Spans {
			file.Chunks[ci].Spans[si].NodeID = alias.NodeID
		}
	}
	dir := writeProvenance(t, paragraphs, provisions)
	if _, err = projectLexicalExclusions(dir, nodes, file.Chunks, coverage); err == nil {
		t.Fatal("accepted retained table text mapped only to another source identity")
	}
}

func TestCanonicalSourceSequence_AcceptsSplitCarriedLeadAliases(t *testing.T) {
	article, clause := "article", "clause"
	clauseLead := strings.Repeat("c", 25)
	nodes := []Node{
		{NodeID: article, Kind: "dieu", Path: "dieu-1", Text: strings.Repeat("a", 70)},
		{NodeID: clause, ParentNodeID: &article, Kind: "khoan", Path: "dieu-1/khoan-1", Text: clauseLead},
		{NodeID: "point-1", ParentNodeID: &clause, Kind: "diem", Path: "dieu-1/khoan-1/diem-a", Text: strings.Repeat("p", 20)},
		{NodeID: "point-2", ParentNodeID: &clause, Kind: "diem", Path: "dieu-1/khoan-1/diem-b", Ordinal: 1, Text: strings.Repeat("q", 20)},
	}
	recipe := Recipe2()
	recipe.BodyLimit, recipe.MinimumRunes = 30, 1
	file, _, err := Split(nodes, Meta{Key: "vn:synthetic:1"}, recipe)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[sourceOffset]int)
	repeated := false
	for ci, c := range file.Chunks {
		for _, span := range c.Spans {
			if span.NodeID != clause {
				continue
			}
			rangeKey := sourceOffset{start: span.Start, end: span.End}
			if first, ok := seen[rangeKey]; ok && first != ci {
				repeated = true
			}
			seen[rangeKey] = ci
		}
	}
	if !repeated {
		t.Fatal("Split fixture did not repeat a carried lead")
	}
	if err = validateCanonicalSourceSequence(file.Chunks); err != nil {
		t.Fatalf("valid carried-lead source order rejected: %v", err)
	}
}

func TestProjectLexicalExclusions_SplitAcceptsChildAliasAfterParentOwnSuffix(t *testing.T) {
	body := `<p>intro paragraph with enough substantive text</p><table><tr><td>child table content is substantive</td></tr></table><p>trailer paragraph with enough substantive text</p>`
	paragraphs, err := textparse.ParagraphsFromHTML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(paragraphs))
	for i, paragraph := range paragraphs {
		lines[i] = paragraph.Text
	}
	parentID := "neutral-parent"
	parent := Node{NodeID: parentID, Kind: "other", Ordinal: 1, Path: "doan-1", Text: strings.Join(lines, "\n")}
	child := Node{NodeID: "neutral-child", ParentNodeID: &parentID, Kind: "other", Ordinal: 2, Path: "doan-1/doan-1", Text: paragraphs[1].Text}
	nodes := []Node{parent, child}
	provisions := []textparse.Provision{
		{Kind: parent.Kind, Text: parent.Text, StartOrdinal: 1, EndOrdinal: 3, NodeID: parent.NodeID, Anchor: parent.Path},
		{Kind: child.Kind, Text: child.Text, StartOrdinal: 2, EndOrdinal: 2, NodeID: child.NodeID, Anchor: child.Path, ParentAnchor: parent.Path},
	}
	file, coverage, err := Split(nodes, Meta{Key: "vn:synthetic:1"}, Recipe2())
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Chunks) < 3 || file.Chunks[0].NodeID != parent.NodeID || file.Chunks[1].NodeID != parent.NodeID || file.Chunks[2].NodeID != child.NodeID {
		t.Fatalf("Split() owners = %+v", file.Chunks)
	}
	dir := writeProvenance(t, paragraphs, provisions)
	projected, err := projectLexicalExclusions(dir, nodes, file.Chunks, coverage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = json.Marshal(File{Version: 2, DocumentKey: file.DocumentKey, Chunks: projected}); err != nil {
		t.Fatalf("serialize projected v2 artifact: %v", err)
	}
}

func TestProjectLexicalExclusions_SplitRejectsReciprocalParentChildAliasSwap(t *testing.T) {
	body := `<p>intro unique paragraph has enough content</p><p>shared common phrase</p><table><tr><td>shared common phrase</td></tr></table><p>child tail has enough substantive content</p><p>trailer unique paragraph has enough content</p>`
	paragraphs, err := textparse.ParagraphsFromHTML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(paragraphs))
	for i, paragraph := range paragraphs {
		lines[i] = paragraph.Text
	}
	parentID := "neutral-parent"
	parent := Node{NodeID: parentID, Kind: "other", Ordinal: 1, Path: "doan-1", Text: strings.Join(lines, "\n")}
	child := Node{NodeID: "neutral-child", ParentNodeID: &parentID, Kind: "other", Ordinal: 2, Path: "doan-1/doan-2", Text: paragraphs[2].Text + "\n" + paragraphs[3].Text}
	nodes := []Node{parent, child}
	provisions := []textparse.Provision{
		{Kind: parent.Kind, Text: parent.Text, StartOrdinal: 1, EndOrdinal: 5, NodeID: parent.NodeID, Anchor: parent.Path},
		{Kind: child.Kind, Text: child.Text, StartOrdinal: 3, EndOrdinal: 4, NodeID: child.NodeID, Anchor: child.Path, ParentAnchor: parent.Path},
	}
	file, coverage, err := Split(nodes, Meta{Key: "vn:synthetic:1"}, Recipe2())
	if err != nil || len(file.Chunks) != 3 {
		t.Fatalf("Split() chunks=%d, err=%v", len(file.Chunks), err)
	}
	proseStart := len([]rune(paragraphs[0].Text)) + 1
	tableStart := proseStart + len([]rune(paragraphs[1].Text)) + 1
	phraseLength := len([]rune(paragraphs[1].Text))
	firstParent := file.Chunks[0].Spans[0]
	firstEnd := proseStart + phraseLength
	if firstParent.NodeID != parent.NodeID || firstParent.Start != 0 || firstParent.End != firstEnd {
		t.Fatalf("unexpected parent prefix span: %+v", firstParent)
	}
	file.Chunks[0].Spans = []Span{
		{NodeID: parent.NodeID, Start: firstParent.Start, End: proseStart, ContentStart: firstParent.ContentStart, ContentEnd: firstParent.ContentStart + proseStart, Role: firstParent.Role},
		{NodeID: parent.NodeID, Start: tableStart, End: tableStart + phraseLength, ContentStart: firstParent.ContentStart + proseStart, ContentEnd: firstParent.ContentStart + firstEnd, Role: firstParent.Role},
	}
	childSpans := file.Chunks[2].Spans
	var parentAlias Span
	for _, span := range childSpans {
		if span.NodeID == parent.NodeID {
			parentAlias = span
		}
	}
	if parentAlias.Start != tableStart || parentAlias.End <= tableStart+phraseLength {
		t.Fatalf("unexpected parent alias span: %+v", parentAlias)
	}
	file.Chunks[2].Spans = []Span{
		childSpans[0],
		{NodeID: parent.NodeID, Start: proseStart, End: proseStart + phraseLength, ContentStart: parentAlias.ContentStart, ContentEnd: parentAlias.ContentStart + phraseLength, Role: parentAlias.Role},
		{NodeID: parent.NodeID, Start: tableStart + phraseLength, End: parentAlias.End, ContentStart: parentAlias.ContentStart + phraseLength, ContentEnd: parentAlias.ContentEnd, Role: parentAlias.Role},
	}
	dir := writeProvenance(t, paragraphs, provisions)
	if _, err = projectLexicalExclusions(dir, nodes, file.Chunks, coverage); err == nil {
		t.Fatal("accepted reciprocal source offsets across parent and child aliases")
	}
}

func TestProjectLexicalExclusions_SplitRejectsCrossShardSourceOrderSwap(t *testing.T) {
	body := `<p>` + strings.Repeat("a", 1000) + `</p><table><tr><td>shared common phrase</td></tr></table><p>shared common phrase</p><p>` + strings.Repeat("b", 1000) + `</p>`
	paragraphs, err := textparse.ParagraphsFromHTML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(paragraphs))
	for i, paragraph := range paragraphs {
		lines[i] = paragraph.Text
	}
	node := Node{NodeID: "neutral", Kind: "other", Ordinal: 1, Path: "doan-1", Text: strings.Join(lines, "\n")}
	provision := textparse.Provision{Kind: node.Kind, Text: node.Text, StartOrdinal: 1, EndOrdinal: len(paragraphs), NodeID: node.NodeID, Anchor: node.Path}
	recipe := Recipe2()
	recipe.BodyLimit = 515
	file, coverage, err := Split([]Node{node}, Meta{Key: "vn:synthetic:1"}, recipe)
	if err != nil || len(file.Chunks) != 2 {
		t.Fatalf("Split() chunks=%d, err=%v", len(file.Chunks), err)
	}
	firstStart := len([]rune(paragraphs[0].Text)) + 1
	phraseLength := len([]rune(paragraphs[1].Text))
	secondStart := firstStart + phraseLength + 1
	found := [2]bool{}
	for ci := range file.Chunks {
		for si := range file.Chunks[ci].Spans {
			span := &file.Chunks[ci].Spans[si]
			if ci == 0 && span.Start == firstStart && span.End == firstStart+phraseLength {
				span.Start, span.End = secondStart, secondStart+phraseLength
				found[0] = true
			} else if ci == 1 && span.Start == secondStart && span.End == secondStart+phraseLength {
				span.Start, span.End = firstStart, firstStart+phraseLength
				found[1] = true
			}
		}
	}
	if !found[0] || !found[1] {
		t.Fatalf("Split() did not expose the target spans: found=%v", found)
	}
	dir := writeProvenance(t, paragraphs, []textparse.Provision{provision})
	if _, err = projectLexicalExclusions(dir, []Node{node}, file.Chunks, coverage); err == nil {
		t.Fatal("accepted table/prose source offsets swapped across shards")
	}
}

func TestProjectLexicalExclusions_SplitRejectsReciprocalSiblingIdentitySwap(t *testing.T) {
	body := `<table><tr><td>shared prefix table provision has distinct terms</td></tr></table><p>shared prefix prose provision has different terms</p>`
	paragraphs, err := textparse.ParagraphsFromHTML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	tableNode := Node{NodeID: "table", Kind: "other", Ordinal: 1, Path: "doan-1", Text: paragraphs[0].Text}
	proseNode := Node{NodeID: "prose", Kind: "other", Ordinal: 2, Path: "doan-2", Text: paragraphs[1].Text}
	nodes := []Node{tableNode, proseNode}
	provisions := []textparse.Provision{
		{Kind: "other", Text: tableNode.Text, StartOrdinal: 1, EndOrdinal: 1, NodeID: tableNode.NodeID, Anchor: tableNode.Path},
		{Kind: "other", Text: proseNode.Text, StartOrdinal: 2, EndOrdinal: 2, NodeID: proseNode.NodeID, Anchor: proseNode.Path},
	}
	file, coverage, err := Split(nodes, Meta{Key: "vn:synthetic:1"}, Recipe2())
	if err != nil || len(file.Chunks) != 2 {
		t.Fatalf("Split() chunks=%d, err=%v", len(file.Chunks), err)
	}
	prefixLength := len([]rune("shared prefix"))
	for i := range file.Chunks {
		c := &file.Chunks[i]
		owner := c.NodeID
		other := tableNode.NodeID
		if owner == tableNode.NodeID {
			other = proseNode.NodeID
		}
		end := len([]rune(c.Content))
		c.Spans = []Span{
			{NodeID: other, Start: 0, End: prefixLength, ContentStart: 0, ContentEnd: prefixLength, Role: "body"},
			{NodeID: owner, Start: prefixLength, End: end, ContentStart: prefixLength, ContentEnd: end, Role: "body"},
		}
	}
	dir := writeProvenance(t, paragraphs, provisions)
	if _, err = projectLexicalExclusions(dir, nodes, file.Chunks, coverage); err == nil {
		t.Fatal("accepted reciprocal sibling identity swap")
	}
}

func TestProjectLexicalExclusions_SplitRejectsDuplicateSourceOffsetsWithinNode(t *testing.T) {
	body := `<table><tr><td>same phrase appears before same phrase appears after with enough content</td></tr></table>`
	paragraphs, provisions, nodes, file, coverage := splitProvenance(t, body, Node{NodeID: "neutral", Kind: "other", Path: "doan-1"})
	c := &file.Chunks[0]
	phrase := "same phrase"
	secondByte := strings.Index(c.Content[len(phrase):], phrase) + len(phrase)
	secondStart := len([]rune(c.Content[:secondByte]))
	phraseRunes := len([]rune(phrase))
	c.Spans = append(c.Spans, Span{NodeID: nodes[0].NodeID, Start: 0, End: phraseRunes, ContentStart: secondStart, ContentEnd: secondStart + phraseRunes, Role: "body"})
	dir := writeProvenance(t, paragraphs, provisions)
	if _, err := projectLexicalExclusions(dir, nodes, file.Chunks, coverage); err == nil {
		t.Fatal("accepted duplicate source offsets for one node")
	}
}

func TestProjectLexicalExclusions_MapsNestedAndAdjacentNeutralTables(t *testing.T) {
	paragraphs, provisions, node, c := makeProvenance(t, `<p>intro</p><table><tr><td>outer</td><td><table><tr><td>nested</td></tr></table></td></tr></table><table><tr><td>outer</td></tr></table><p>appendix prose</p><p>outer</p>`, Node{NodeID: "neutral", Kind: "other", Path: "doan-1"})
	dir := writeProvenance(t, paragraphs, provisions)
	got, err := projectLexicalExclusions(dir, []Node{node}, []Chunk{c}, coverageFromChunks([]Chunk{c}))
	if err != nil {
		t.Fatal(err)
	}
	var want []LexicalExclusion
	position := 0
	for _, paragraph := range paragraphs {
		if paragraph.Table {
			want = append(want, LexicalExclusion{Start: position, End: position + len([]rune(paragraph.Text))})
		}
		position += len([]rune(paragraph.Text)) + 1
	}
	if !reflect.DeepEqual(got[0].LexicalExclusions, want) {
		t.Fatalf("exclusions = %+v, want %+v", got[0].LexicalExclusions, want)
	}
}

func TestProjectLexicalExclusions_PreservesArticleLayoutTableAndDescendants(t *testing.T) {
	paragraphs, provisions, article, c := makeProvenance(t, `<table><tr><td>layout article text</td></tr></table>`, Node{NodeID: "article", Kind: "dieu", Path: "dieu-1"})
	childID := "article-child"
	child := Node{NodeID: childID, ParentNodeID: &article.NodeID, Kind: "other", Path: "dieu-1/doan-1", Text: article.Text, Ordinal: 2}
	provisions[0].Ordinal = 1
	provisions = append(provisions, textparse.Provision{Kind: child.Kind, Text: child.Text, StartOrdinal: paragraphs[0].Ordinal, EndOrdinal: paragraphs[0].Ordinal, NodeID: child.NodeID, Anchor: child.Path, ParentAnchor: article.Path, Ordinal: 2})
	c.Spans = append(c.Spans, Span{NodeID: child.NodeID, Start: 0, End: len([]rune(child.Text)), ContentStart: 0, ContentEnd: len([]rune(child.Text)), Role: "body"})
	dir := writeProvenance(t, paragraphs, provisions)
	got, err := projectLexicalExclusions(dir, []Node{article, child}, []Chunk{c}, coverageFromChunks([]Chunk{c}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].LexicalExclusions) != 0 {
		t.Fatalf("article layout text excluded: %+v", got[0].LexicalExclusions)
	}
}

func TestProjectLexicalExclusions_RejectsInconsistentProvenance(t *testing.T) {
	paragraphs, provisions, node, c := makeProvenance(t, `<p>neutral prose</p><table><tr><td>table value</td></tr></table>`, Node{NodeID: "neutral", Kind: "other", Path: "doan-1"})
	for _, tc := range []struct {
		name      string
		mutate    func(*[]textparse.Provision, *Node, *Chunk)
		wantError bool
	}{
		{name: "missing provision", mutate: func(records *[]textparse.Provision, _ *Node, _ *Chunk) { *records = nil }, wantError: true},
		{name: "text mismatch", mutate: func(records *[]textparse.Provision, _ *Node, _ *Chunk) { (*records)[0].Text = "different" }, wantError: true},
		{name: "ancestry mismatch", mutate: func(records *[]textparse.Provision, _ *Node, _ *Chunk) { (*records)[0].ParentAnchor = "missing-parent" }, wantError: true},
		{name: "invalid span mapping", mutate: func(_ *[]textparse.Provision, _ *Node, chunk *Chunk) { chunk.Spans[0].ContentEnd-- }, wantError: true},
		{name: "unmapped content", mutate: func(_ *[]textparse.Provision, _ *Node, chunk *Chunk) {
			start := len([]rune("neutral prose")) + 1
			end := start + len([]rune("table value"))
			total := len([]rune(chunk.Content))
			chunk.Spans = []Span{
				{NodeID: "neutral", Start: 0, End: start, ContentStart: 0, ContentEnd: start, Role: "body"},
				{NodeID: "neutral", Start: end, End: total, ContentStart: end, ContentEnd: total, Role: "body"},
			}
		}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			records := append([]textparse.Provision(nil), provisions...)
			changedNode, changedChunk := node, c
			tc.mutate(&records, &changedNode, &changedChunk)
			dir := writeProvenance(t, paragraphs, records)
			got, err := projectLexicalExclusions(dir, []Node{changedNode}, []Chunk{changedChunk}, coverageFromChunks([]Chunk{changedChunk}))
			if tc.wantError != (err != nil) {
				t.Fatalf("projectLexicalExclusions() error = %v", err)
			}
			if err == nil && len(got[0].LexicalExclusions) == 0 {
				t.Fatal("expected neutral table exclusion")
			}
		})
	}
}

func TestProjectLexicalExclusions_NonHTMLSourceKeepsAllContent(t *testing.T) {
	chunk := Chunk{Ordinal: 0, Content: "source tree content"}
	dir := writeTranscription(t, "source_tree", nil, nil)
	got, err := projectLexicalExclusions(dir, nil, []Chunk{chunk}, Coverage{})
	if err != nil || got[0].LexicalExclusions == nil || len(got[0].LexicalExclusions) != 0 {
		t.Fatalf("source-tree exclusions = %+v, %v", got, err)
	}
}

func TestProjectLexicalExclusions_RejectsMissingTextArtifact(t *testing.T) {
	if _, err := projectLexicalExclusions(t.TempDir(), nil, nil, Coverage{}); err == nil {
		t.Fatal("accepted missing text.json")
	}
}

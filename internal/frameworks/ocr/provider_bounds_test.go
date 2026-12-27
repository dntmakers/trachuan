package ocr

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unsafe"
)

const denseVisionSymbols = 30_000
const denseVisionNodes = 480_014

func denseVisionFixture() []byte {
	symbol := `{"text":"x","boundingBox":{"vertices":[{"x":0,"y":0},{"x":1,"y":0},{"x":1,"y":1},{"x":0,"y":1}]}}`
	symbols := strings.Repeat(symbol+",", denseVisionSymbols-1) + symbol
	return []byte(`{"responses":[{"fullTextAnnotation":{"text":"` + strings.Repeat("x", denseVisionSymbols) + `","pages":[{"blocks":[{"paragraphs":[{"words":[{"symbols":[` + symbols + `]}]}]}]}]}}]}`)
}

func TestProviderBounds_RejectsWideVision(t *testing.T) {
	data := []byte(`{"responses":[{}],"unused":[` + strings.Repeat("0,", 1_000_000) + `0]}`)
	if len(data) >= 50_000_000 {
		t.Fatal("fixture exceeds response byte limit")
	}
	if _, err := parseProviderJSON(data, visionProvider); err == nil {
		t.Fatal("accepted excessive node count")
	}
}

func TestProviderBounds_RejectsDeepVision(t *testing.T) {
	data := []byte(`{"responses":[{}],"unused":` + strings.Repeat("[", 33) + `0` + strings.Repeat("]", 33) + `}`)
	if _, err := parseProviderJSON(data, visionProvider); err == nil {
		t.Fatal("accepted excessive nesting")
	}
}

func TestProviderBounds_AcceptsDenseSinglePage(t *testing.T) {
	t.Parallel()
	data := denseVisionFixture()
	if len(data) >= 50_000_000 {
		t.Fatal("fixture exceeds response byte limit")
	}
	tree, err := parseProviderJSON(data, visionProvider)
	if err != nil || !tree.valid {
		t.Fatalf("dense page rejected: %v", err)
	}
	if count := countProviderValues(tree); count != denseVisionNodes {
		t.Fatalf("dense page nodes=%d want=%d", count, denseVisionNodes)
	}
	text, err := visionText(tree)
	if err != nil || len(text) != denseVisionSymbols {
		t.Fatalf("dense page text length=%d error=%v", len(text), err)
	}
}

func BenchmarkProviderBounds_DenseSinglePage(b *testing.B) {
	data := denseVisionFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tree, err := parseProviderJSON(data, visionProvider)
		if err != nil || !tree.valid {
			b.Fatalf("dense page rejected: %v", err)
		}
	}
	b.ReportMetric(float64(unsafe.Sizeof(providerValue{})), "struct-B/node")
	b.ReportMetric(float64(denseVisionNodes), "nodes/op")
}

func TestProviderBounds_OverLimitClaudeUsageIsUncertain(t *testing.T) {
	usage := `"usage":{"input_tokens":2,"output_tokens":1}`
	content := `"content":[` + strings.Repeat("0,", 100_000) + `0]`
	for _, data := range []string{`{` + usage + `,` + content + `}`, `{` + content + `,` + usage + `}`} {
		if len(data) >= 16*1024*1024 {
			t.Fatal("fixture exceeds response byte limit")
		}
		if _, err := parseClaudeUsage([]byte(data)); err == nil {
			t.Fatal("accepted usage from an incomplete traversal")
		}
	}
	deep := `{` + usage + `,"content":` + strings.Repeat("[", 17) + `0` + strings.Repeat("]", 17) + `}`
	if _, err := parseClaudeUsage([]byte(deep)); err == nil {
		t.Fatal("accepted usage from excessive nesting")
	}
}

func TestProviderBounds_RejectsOversizedTokenCountTree(t *testing.T) {
	data := []byte(`{"input_tokens":1,"metadata":[` + strings.Repeat("0,", 4096) + `0]}`)
	tree, err := parseProviderJSON(data, countProvider)
	if err == nil {
		if _, countErr := tokenCountFromProvider(tree); countErr == nil {
			t.Fatal("accepted oversized token count response")
		}
	}
}

func TestProviderBounds_AcceptsExactVisionNodeAndDepthLimits(t *testing.T) {
	nodes := visionMaxNodes - 4
	data := []byte(`{"responses":[{}],"unused":[` + strings.Repeat("0,", nodes-1) + `0]}`)
	tree, err := parseProviderJSON(data, visionProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum node count rejected: %v", err)
	}
	if text, textErr := visionText(tree); textErr != nil || text != "" {
		t.Fatalf("empty page: %q %v", text, textErr)
	}
	depth := []byte(`{"responses":[{}],"unused":` + strings.Repeat("[", visionMaxDepth-1) + `0` + strings.Repeat("]", visionMaxDepth-1) + `}`)
	tree, err = parseProviderJSON(depth, visionProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum depth rejected: %v", err)
	}
}

func TestProviderBounds_AcceptsExactCountNodeLimit(t *testing.T) {
	nodes := countMaxNodes - 3
	data := []byte(`{"input_tokens":1,"metadata":[` + strings.Repeat("0,", nodes-1) + `0]}`)
	tree, err := parseProviderJSON(data, countProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum count response rejected: %v", err)
	}
	if count, countErr := tokenCountFromProvider(tree); countErr != nil || count != 1 {
		t.Fatalf("count=%d error=%v", count, countErr)
	}
}

func TestProviderBounds_AcceptsMaximumCheckerPages(t *testing.T) {
	var payload strings.Builder
	payload.WriteString(`{"wrong_document":false,"coverage":[`)
	pages := make([]Page, maxPages)
	for i := range pages {
		if i > 0 {
			payload.WriteByte(',')
		}
		fmt.Fprintf(&payload, `{"page":%d,"readable":true,"missing_text":false}`, i+1)
		pages[i] = Page{Image: []byte("invented"), Text: "invented"}
	}
	payload.WriteString(`],"findings":[]}`)
	text, _ := json.Marshal(payload.String())
	data := []byte(`{"stop_reason":"end_turn","content":[{"type":"text","text":` + string(text) + `}],"usage":{"input_tokens":968000,"output_tokens":32000}}`)
	tree, err := parseProviderJSON(data, checkerProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum checker response rejected: %v", err)
	}
	if _, err := validateCheckResponseFromProvider(tree, pages); err != nil {
		t.Fatal(err)
	}
}

func countProviderValues(value *providerValue) int {
	total := 1
	for _, child := range value.object {
		total += countProviderValues(child)
	}
	for _, child := range value.array {
		total += countProviderValues(child)
	}
	return total
}

func TestProviderBounds_AcceptsExactCheckerNodeAndDepthLimits(t *testing.T) {
	nodes := checkerMaxNodes - 10
	data := []byte(`{"usage":{"input_tokens":1,"output_tokens":1},"stop_reason":"end_turn","content":[{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}],"unused":[` + strings.Repeat("0,", nodes-1) + `0]}`)
	tree, err := parseProviderJSON(data, checkerProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum checker nodes rejected: %v", err)
	}
	if validateErr := validateMessagePagesFromProvider(tree); validateErr != nil {
		t.Fatal(validateErr)
	}
	depth := []byte(`{"usage":{"input_tokens":1,"output_tokens":1},"stop_reason":"end_turn","content":[{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}],"unused":` + strings.Repeat("[", checkerMaxDepth-1) + `0` + strings.Repeat("]", checkerMaxDepth-1) + `}`)
	tree, err = parseProviderJSON(depth, checkerProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum checker depth rejected: %v", err)
	}
	if validateErr := validateMessagePagesFromProvider(tree); validateErr != nil {
		t.Fatal(validateErr)
	}
}

func TestProviderBounds_TokenCountDepthBoundary(t *testing.T) {
	response := func(n int) []byte {
		return []byte(`{"input_tokens":1,"metadata":` + strings.Repeat("[", n) + `0` + strings.Repeat("]", n) + `}`)
	}
	tree, err := parseProviderJSON(response(countMaxDepth-1), countProvider)
	if err != nil || !tree.valid {
		t.Fatalf("maximum count depth rejected: %v", err)
	}
	if _, err := tokenCountFromProvider(tree); err != nil {
		t.Fatal(err)
	}
	if _, err := parseProviderJSON(response(countMaxDepth), countProvider); err == nil {
		t.Fatal("accepted excessive token-count depth")
	}
}

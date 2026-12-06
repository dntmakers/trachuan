package extract

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/internal/releasechanges"
)

func checkComponentBudgetBoundary(t *testing.T, expected componentArtifact, serialize func(int64) (componentArtifact, error)) {
	t.Helper()
	limit := int64(max(len(expected.Text), len(expected.Body), len(expected.Provisions), len(expected.Report)))
	got, err := serialize(limit)
	if err != nil || !bytes.Equal(got.Text, expected.Text) || !bytes.Equal(got.Body, expected.Body) || !bytes.Equal(got.Provisions, expected.Provisions) || !bytes.Equal(got.Report, expected.Report) {
		t.Fatalf("exact budget: %v", err)
	}
	got, err = serialize(limit - 1)
	if err == nil || len(got.Text)+len(got.Body)+len(got.Provisions)+len(got.Report) != 0 {
		t.Fatal("accepted over-budget member or returned partial output")
	}
}

func TestComponentWriter_PerMemberBudget(t *testing.T) {
	s := New()
	snapshot := componentWriterSnapshot(t, s, "[]")
	detector := detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}
	text, err := marshalV1TextRecordWithInputs(nil, selection{source: "source_tree"}, detector)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*bodyExtract)
		member func(componentArtifact) []byte
	}{
		{"body", func(b *bodyExtract) {
			b.Inputs.Members = append(b.Inputs.Members, bodyInputMember{Role: "metadata", SourceName: strings.Repeat("m", 1024), Fields: map[string]any{}})
		}, func(a componentArtifact) []byte { return a.Body }},
		{"provisions", func(b *bodyExtract) { b.Provisions[0].Text = strings.Repeat("<", 1024) }, func(a componentArtifact) []byte { return a.Provisions }},
		{"report", func(b *bodyExtract) {
			b.Gaps = append(b.Gaps, stage.Gap{Kind: "table_text", Detail: strings.Repeat("<", 1024)})
		}, func(a componentArtifact) []byte { return a.Report }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHash(), Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "source_tree", Provisions: []provision{{NodeID: "n1", Kind: "dieu", Ordinal: 1}}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detector}
			tc.mutate(&body)
			members, serializeErr := s.serializeComponentBody(snapshot, body, text)
			if serializeErr != nil {
				t.Fatal(serializeErr)
			}
			if len(tc.member(members)) != max(len(members.Text), len(members.Body), len(members.Provisions), len(members.Report)) {
				t.Fatalf("%s is not the limiting member", tc.name)
			}
			checkComponentBudgetBoundary(t, members, func(limit int64) (componentArtifact, error) {
				return s.serializeComponentBodyLimited(snapshot, body, text, limit)
			})
		})
	}
}

func TestComponentMemberBudget_EscapedCellsAndKeys(t *testing.T) {
	locator := `file:<hash>`
	node := componentNodeMetadata{Component: "a", TextSource: "docx", Locator: &locator, Cells: []string{"<|&\n", "", `"quoted"`}}
	object := map[string]componentNodeMetadata{"node<&": node}
	encoded, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	budget := componentMemberBudget{limit: int64(len(encoded)), used: 2}
	if err = budget.addMapEntry("node<&", node, false); err != nil || budget.used != int64(len(encoded)) {
		t.Fatalf("used=%d want=%d err=%v", budget.used, len(encoded), err)
	}
	budget = componentMemberBudget{limit: int64(len(encoded) - 1), used: 2}
	if err = budget.addMapEntry("node<&", node, false); err == nil {
		t.Fatal("accepted escaping over budget")
	}
}

func TestBoundedComponentJSON_CanonicalizesInvalidMapKeys(t *testing.T) {
	value := map[string]any{string([]byte{0xff}): "invalid", "😀": "valid"}
	standard, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	want, err := releasechanges.CanonicalPayload(standard)
	if err != nil {
		t.Fatal(err)
	}
	got, err := boundedComponentJSON(value, int64(len(want)), true)
	if err != nil || string(got) != want {
		t.Fatalf("got=%s want=%s err=%v", got, want, err)
	}
}

func TestBoundedComponentJSON_BodyEncodingParity(t *testing.T) {
	body := bodyExtract{Version: 1, Key: "vn:vbpl:1", Inputs: bodyInputs{Members: []bodyInputMember{{Role: "metadata", SourceName: "detail", Fields: map[string]any{"Number": "<&\n"}}}, Candidates: []bodyInputMember{}}, Provisions: []provision{{NodeID: "id", Ordinal: 1, Text: "\n<>"}}, Locators: map[string]string{"id": "loc"}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "checked", OCRCheckDetails: &fetch.OCRCheckDetails{EngineID: "engine", Items: []fetch.OCRCheckItem{{Kind: "article_label", Location: &fetch.OCRLocation{StartLine: 1}}}}}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
	standard, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := releasechanges.CanonicalPayload(standard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		canonical bool
		want      []byte
	}{{false, standard}, {true, []byte(canonical)}} {
		got, encodeErr := boundedComponentJSON(body, int64(len(tc.want)), tc.canonical)
		if encodeErr != nil || !bytes.Equal(got, tc.want) {
			t.Fatalf("canonical=%v got=%s want=%s err=%v", tc.canonical, got, tc.want, encodeErr)
		}
	}
}

func TestBoundedComponentJSON_RawMessageParity(t *testing.T) {
	value := map[string]json.RawMessage{"raw": json.RawMessage(`{ "z": "<", "a": ">" }`), "unicode": json.RawMessage(`{"escaped":"` + string([]byte{92}) + `u003c","separator":"` + string(rune(0x2028)) + `"}`)}
	want, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	got, err := boundedComponentJSON(value, int64(len(want)), false)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("got=%s want=%s err=%v", got, want, err)
	}
}

func TestBoundedComponentJSON_ExactBytesAndLimit(t *testing.T) {
	value := map[string]any{"<key>": []any{"line\n<&\"", "ắ", "", nil, " ", string([]byte{0xff})}, "number": 17, "nested": map[string]any{"x": true}}
	standard, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := releasechanges.CanonicalPayload(standard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		canonical bool
		want      string
	}{
		{"standard", false, string(standard)},
		{"canonical", true, canonical},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, encodeErr := boundedComponentJSON(value, int64(len(tc.want)), tc.canonical)
			if encodeErr != nil || string(got) != tc.want {
				t.Fatalf("got=%q want=%q err=%v", got, tc.want, encodeErr)
			}
			got, encodeErr = boundedComponentJSON(value, int64(len(tc.want)-1), tc.canonical)
			if encodeErr == nil || got != nil {
				t.Fatal("accepted one byte over limit")
			}
		})
	}
}

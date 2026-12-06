package build

import (
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func TestSparseText_FormatsDimensions(t *testing.T) {
	got := sparseText(lexical.Vector{{Index: 1, Value: 0.5}, {Index: 4, Value: 2}})
	if got != "{1:0.5,4:2}/1048576" {
		t.Fatalf("got %q", got)
	}
}

func TestLexicalInput_ExcludesRuneIntervalsAndKeepsPrefixOnlyForSubstantiveText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		chunk chunk.Chunk
		want  string
	}{
		{
			name:  "mixed",
			chunk: chunk.Chunk{Content: "đầu bảng cuối", ContextPrefix: "prefix", LexicalExclusions: []chunk.LexicalExclusion{{Start: 4, End: 9}}},
			want:  "đầu  cuối prefix",
		},
		{
			name:  "table only",
			chunk: chunk.Chunk{Content: "bảng", ContextPrefix: "prefix", LexicalExclusions: []chunk.LexicalExclusion{{Start: 0, End: 4}}},
			want:  "",
		},
		{
			name:  "no exclusions",
			chunk: chunk.Chunk{Content: "nội dung", ContextPrefix: "prefix", LexicalExclusions: []chunk.LexicalExclusion{}},
			want:  "nội dung prefix",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lexicalInput(2, tc.chunk)
			if err != nil || got != tc.want {
				t.Fatalf("lexicalInput() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestLexicalInput_VersionOneKeepsAllContent(t *testing.T) {
	got, err := lexicalInput(1, chunk.Chunk{Content: "đầu bảng cuối", ContextPrefix: "prefix", LexicalExclusions: []chunk.LexicalExclusion{{Start: 4, End: 9}}})
	if err != nil || got != "đầu bảng cuối prefix" {
		t.Fatalf("lexicalInput() = %q, %v", got, err)
	}
}

func TestLexicalInput_RejectsInvalidExclusions(t *testing.T) {
	for _, exclusions := range [][]chunk.LexicalExclusion{
		nil,
		{{Start: 4, End: 99}},
		{{Start: 1, End: 3}, {Start: 3, End: 4}},
		{{Start: 3, End: 4}, {Start: 1, End: 2}},
	} {
		if _, err := lexicalInput(2, chunk.Chunk{Content: "nội dung", LexicalExclusions: exclusions}); err == nil {
			t.Fatalf("lexicalInput() accepted invalid exclusions: %+v", exclusions)
		}
	}
}

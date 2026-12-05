package chunk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeChunkArtifact(t *testing.T, version int, chunks string) string {
	t.Helper()
	dir := t.TempDir()
	data := `{"version":` + string(rune('0'+version)) + `,"document_key":"doc","chunks":[` + chunks + `]}`
	if err := os.WriteFile(filepath.Join(dir, "chunks.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	coverage := `{"version":1,"document_key":"doc","gaps":[],"omissions":[],"covered_ranges":[],"whitespace_ranges":[]}`
	if err := os.WriteFile(filepath.Join(dir, "coverage.json"), []byte(coverage), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFile_VersionOneBytesPreserveNilEmptyAndPopulatedChunks(t *testing.T) {
	for _, tc := range []struct {
		name string
		file File
		want string
	}{
		{
			name: "nil",
			file: File{Version: 1, DocumentKey: "doc"},
			want: `{"version":1,"document_key":"doc","fetch_sha256":"","extract_sha256":"","chunks":null}`,
		},
		{
			name: "empty",
			file: File{Version: 1, DocumentKey: "doc", Chunks: []Chunk{}},
			want: `{"version":1,"document_key":"doc","fetch_sha256":"","extract_sha256":"","chunks":[]}`,
		},
		{
			name: "populated",
			file: File{Version: 1, DocumentKey: "doc", Chunks: []Chunk{{Ordinal: 1, Content: "text"}}},
			want: `{"version":1,"document_key":"doc","fetch_sha256":"","extract_sha256":"","chunks":[{"ordinal":1,"node_id":"","anchor":"","context_prefix":"","content":"text","rough_tokens":0,"spans":null}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.file)
			if err != nil || string(got) != tc.want {
				t.Fatalf("MarshalJSON() = %s, %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestFile_MarshalsVersionSpecificExclusionFields(t *testing.T) {
	legacy, err := json.Marshal(File{Version: 1, DocumentKey: "doc", Chunks: []Chunk{{Ordinal: 0, Content: "text"}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), "lexical_exclusions") {
		t.Fatalf("legacy artifact gained an exclusion field: %s", legacy)
	}
	candidate, err := json.Marshal(File{Version: 2, DocumentKey: "doc", Chunks: []Chunk{{Ordinal: 0, Content: "text", LexicalExclusions: []LexicalExclusion{}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(candidate), `"lexical_exclusions":[]`) {
		t.Fatalf("version two artifact omitted empty exclusions: %s", candidate)
	}
}

func TestReadArtifact_AdmitsVersionOneAndTwo(t *testing.T) {
	for _, version := range []int{1, 2} {
		t.Run(strings.Repeat("v", version), func(t *testing.T) {
			chunkJSON := `{"ordinal":0,"content":"a table b"}`
			if version == 2 {
				chunkJSON = `{"ordinal":0,"content":"a table b","lexical_exclusions":[]}`
			}
			file, _, err := ReadArtifact(writeChunkArtifact(t, version, chunkJSON))
			if err != nil || file.Version != version || len(file.Chunks) != 1 {
				t.Fatalf("ReadArtifact() = (%+v, %v)", file, err)
			}
		})
	}
}

func TestReadArtifact_RejectsMalformedVersionTwoExclusions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
	}{
		{name: "missing start", field: `,"lexical_exclusions":[{"end":4}]`},
		{name: "null start", field: `,"lexical_exclusions":[{"start":null,"end":4}]`},
		{name: "missing end", field: `,"lexical_exclusions":[{"start":1}]`},
		{name: "null end", field: `,"lexical_exclusions":[{"start":1,"end":null}]`},
		{name: "empty", field: `,"lexical_exclusions":[{"start":1,"end":1}]`},
		{name: "negative", field: `,"lexical_exclusions":[{"start":-1,"end":1}]`},
		{name: "out of bounds", field: `,"lexical_exclusions":[{"start":0,"end":10}]`},
		{name: "overlap", field: `,"lexical_exclusions":[{"start":1,"end":4},{"start":3,"end":5}]`},
		{name: "unsorted", field: `,"lexical_exclusions":[{"start":4,"end":5},{"start":1,"end":2}]`},
		{name: "touching", field: `,"lexical_exclusions":[{"start":1,"end":2},{"start":2,"end":3}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chunkJSON := `{"ordinal":0,"content":"a table b"` + tc.field + `}`
			if _, _, err := ReadArtifact(writeChunkArtifact(t, 2, chunkJSON)); err == nil {
				t.Fatal("ReadArtifact() accepted malformed exclusions")
			}
		})
	}
}

func TestReadArtifact_ExclusionBoundsUseRunes(t *testing.T) {
	chunkJSON := `{"ordinal":0,"content":"Điều bảng cuối","lexical_exclusions":[{"start":5,"end":10}]}`
	if _, _, err := ReadArtifact(writeChunkArtifact(t, 2, chunkJSON)); err != nil {
		t.Fatalf("ReadArtifact() rejected rune offsets: %v", err)
	}
}

func TestReadArtifact_RejectsUnknownVersion(t *testing.T) {
	if _, _, err := ReadArtifact(writeChunkArtifact(t, 3, `{"ordinal":0,"content":"text"}`)); err == nil {
		t.Fatal("ReadArtifact() accepted unknown version")
	}
}

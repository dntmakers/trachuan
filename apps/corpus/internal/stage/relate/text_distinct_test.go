package relate

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/internal/retrieval"
)

func TestDistinctTargets_NumberVersion(t *testing.T) {
	normalize, ok := retrieval.NumberNormalizer(numberVersionV6)
	if !ok {
		t.Fatal("unknown number version")
	}
	row, gap := distinctTarget([]relation{{TargetVBPLID: "42", TargetNumber: "A\t B"}}, "A B", normalize)
	if gap != "" || row.TargetVBPLID != "42" {
		t.Fatalf("row=%+v gap=%s", row, gap)
	}
}

func TestStage_DefaultLegacyBytes(t *testing.T) {
	dir := t.TempDir()
	writeTextFixture(t, dir, "report.json", []stage.Gap{})
	writeTextFixture(t, dir, "provisions.json", []chunk.Node{{NodeID: "a", Kind: "dieu", Text: "Bãi bỏ Điều 5 của Thông tư 19/2018/TT-NHNN."}})
	links := []relation{{TargetVBPLID: "42", TargetNumber: "19/2018/TT-NHNN"}, {TargetVBPLID: "42", TargetNumber: "19/2018/TT-NHNN"}}
	rows, report, err := New().textRelations(dir, links, map[string]string{"NHNN": "NHNN"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(struct {
		Rows   []relation  `json:"rows"`
		Report *textReport `json:"report"`
	}{rows, report})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"rows":[{"ordinal":0,"kind":"","raw_code":"","raw_label":"","method":"","evidence":"","target_vbpl_id":"42","target_number":"19/2018/TT-NHNN","source_node_id":null,"target_node_id":null},{"ordinal":0,"kind":"","raw_code":"","raw_label":"","method":"","evidence":"","target_vbpl_id":"42","target_number":"19/2018/TT-NHNN","source_node_id":null,"target_node_id":null}],"report":{"emitted":{},"gaps":{"relation_text_ambiguous_target":1},"gap_details":[{"name":"relation_text_ambiguous_target","detail":"19/2018/TT-NHNN","source_node_id":"a"}]}}`
	if string(got) != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestDistinctTargets(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		for _, tc := range []struct {
			name  string
			links []relation
			gap   string
			want  string
		}{
			{name: "same id across kinds", links: []relation{{Ordinal: 4, Kind: "repeals", TargetVBPLID: "42", TargetNumber: "19/2018/TT-NHNN"}, {Ordinal: 2, Kind: "suspends", TargetVBPLID: "42", TargetNumber: "19 / 2018 / TT - NHNN"}}, want: "19 / 2018 / TT - NHNN"},
			{name: "different ids", links: []relation{{TargetVBPLID: "42", TargetNumber: "19/2018/TT-NHNN"}, {TargetVBPLID: "43", TargetNumber: "19/2018/TT-NHNN"}}, gap: "relation_text_ambiguous_target"},
			{name: "empty id", links: []relation{{TargetNumber: "19/2018/TT-NHNN"}}, gap: "relation_text_unlinked_target"},
		} {
			t.Run(tc.name+map[bool]string{true: " scoped", false: " direct"}[scoped], func(t *testing.T) {
				dir := t.TempDir()
				text := "Bãi bỏ Điều 5 của Thông tư 19/2018/TT-NHNN."
				if scoped {
					text = "Điều 1. Sửa đổi một số điều của Thông tư 19/2018/TT-NHNN như sau:\n1. Bãi bỏ Điều 5."
				}
				writeTextFixture(t, dir, "report.json", []stage.Gap{})
				writeTextFixture(t, dir, "provisions.json", []chunk.Node{{NodeID: "a", Kind: "dieu", Text: text}})
				for i := 0; i < 2; i++ {
					rows, report, err := NewV6().textRelations(dir, tc.links, map[string]string{"NHNN": "NHNN"})
					if err != nil {
						t.Fatal(err)
					}
					if tc.gap != "" {
						if len(rows) != len(tc.links) || report.Gaps[tc.gap] != 1 {
							t.Fatalf("rows=%+v report=%+v", rows, report)
						}
					} else if len(rows) != len(tc.links)+1 || rows[len(tc.links)].TargetNumber != tc.want {
						t.Fatalf("rows=%+v report=%+v", rows, report)
					}
					if len(tc.links) > 1 {
						tc.links[0], tc.links[1] = tc.links[1], tc.links[0]
					}
				}
			})
		}
	}
}

package build

import (
	"reflect"
	"sort"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func TestInheritance_MatcherParityWithDraw(t *testing.T) {
	codes := map[string]int64{"1.1": 2, "1.1.c1": 3, "1.1.c1.m1": 4, "1.2": 6}
	nodes := map[int64]taxonomyNode{2: {id: 2, level: 2, code: "1.1"}, 3: {id: 3, level: 3, parent: 2, code: "1.1.c1"}, 4: {id: 4, level: 4, parent: 3, code: "1.1.c1.m1"}, 6: {id: 6, level: 2, code: "1.2"}}
	articles := []taxonomy.InheritanceArticle{
		{ID: 1, DocumentID: 10, Anchor: "dieu-1", Heading: "Phạm  VI\tđiều chỉnh", Seeds: []string{"1.1.c1"}},
		{ID: 2, DocumentID: 20, Anchor: "dieu-1", Heading: " phạm vi điều chỉnh ", Consolidated: true},
		{ID: 3, DocumentID: 10, Anchor: "dieu-2", Heading: "", Seeds: []string{"1.1"}},
		{ID: 4, DocumentID: 20, Anchor: "dieu-2", Heading: "Mục đích", Consolidated: true},
		{ID: 5, DocumentID: 10, Anchor: "dieu-3", Heading: "Đối tượng", Seeds: []string{"1.1"}},
		{ID: 6, DocumentID: 20, Anchor: "dieu-3", Heading: " \t", Consolidated: true},
		{ID: 7, DocumentID: 10, Anchor: "dieu-4a", Heading: "Giải thích", Seeds: []string{"1.1"}},
		{ID: 8, DocumentID: 20, Anchor: "dieu-4a", Heading: "Giải thích", Consolidated: true},
		{ID: 9, DocumentID: 10, Anchor: "khoan-5", Heading: "Khoản", Seeds: []string{"1.1"}},
		{ID: 10, DocumentID: 20, Anchor: "khoan-5", Heading: "Khoản", Consolidated: true},
		{ID: 11, DocumentID: 30, Anchor: "dieu-1", Heading: "phạm vi điều chỉnh", Consolidated: true},
		{ID: 12, DocumentID: 10, Anchor: "dieu-6", Heading: "Nguyên tắc", Seeds: []string{"1.1.c1.m1"}},
		{ID: 13, DocumentID: 40, Anchor: "dieu-6", Heading: "nguyên tắc", Seeds: []string{"1.2", "1.1.c1.m1"}},
		{ID: 14, DocumentID: 20, Anchor: "dieu-6", Heading: "NGUYÊN TẮC", Consolidated: true},
		{ID: 15, DocumentID: 20, Anchor: "dieu-7", Heading: "Hiệu lực", Consolidated: true, Seeds: []string{"1.1"}},
		{ID: 16, DocumentID: 10, Anchor: "dieu-7", Heading: "Hiệu lực", Seeds: []string{"1.2"}},
		{ID: 17, DocumentID: 50, Anchor: "dieu-8", Heading: "Điều khoản", Seeds: []string{"1.1"}},
		{ID: 18, DocumentID: 10, Anchor: "dieu-8", Heading: "Điều khoản"},
		{ID: 19, DocumentID: 20, Anchor: "dieu-8", Heading: "Điều khoản", Consolidated: true},
		{ID: 20, DocumentID: 60, Anchor: "dieu-6", Heading: "Nguyên tắc"},
	}
	sources := map[int64][]int64{20: {10, 40}, 30: {20}, 10: {50}, 60: {10}}
	want := map[int64][]string{2: {"1.1.c1"}, 14: {"1.1.c1.m1", "1.2"}}
	draw := taxonomy.InheritanceCandidates(articles, sources)
	if !reflect.DeepEqual(draw, want) {
		t.Fatalf("draw candidates %v, want %v", draw, want)
	}
	var buildArticles []inheritanceArticle
	for _, a := range articles {
		converted := inheritanceArticle{id: a.ID, doc: a.DocumentID, anchor: a.Anchor, heading: a.Heading, consolidated: a.Consolidated}
		for _, code := range a.Seeds {
			converted.seeds = append(converted.seeds, codes[code])
		}
		buildArticles = append(buildArticles, converted)
	}
	got := map[int64][]string{}
	for id, inherited := range inheritArticles(buildArticles, sources, nodes).assignments {
		for node := range inherited {
			got[id] = append(got[id], nodes[node].code)
		}
		sort.Strings(got[id])
	}
	if !reflect.DeepEqual(got, draw) {
		t.Fatalf("build matcher %v, draw matcher %v", got, draw)
	}
}

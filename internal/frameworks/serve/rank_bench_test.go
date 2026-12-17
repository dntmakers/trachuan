package serve

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func benchFixture(recipeVersion int) (*Engine, []candidate, map[int64]*control, map[int64]*control) {
	e := &Engine{release: "20990101", key: []byte(strings.Repeat("s", 32)), recipe: rankRecipe(), partitions: map[int64]*partition{}}
	if recipeVersion == 4 {
		entitled := .5
		e.recipe.Version, e.recipe.Status, e.recipe.Abstention.EntitledThreshold = 4, "measured", &entitled
	}
	controls := map[int64]*control{}
	allowed := map[int64]*control{}
	var chunks []candidate
	for i, v := range []struct {
		code, edition, access string
		count                 int
	}{
		{"fw-alpha", "2", "licensed", 30}, {"fw-alpha", "1", "licensed", 30},
		{"fw-beta", "1", "free", 60}, {"fw-gamma", "1", "licensed", 12},
	} {
		id := int64(i + 1)
		handle := "fw:" + v.code + ":" + v.edition
		e.versions = append(e.versions, version{id: id, ordinal: i, handle: handle, info: Framework{Code: v.code, Version: v.edition, Access: v.access}})
		part := &partition{handle: handle, controls: map[int64]*control{}, citations: map[string]*control{}}
		for n := 1; n <= v.count; n++ {
			cid := id*1000 + int64(n)
			citation := fmt.Sprintf("C-%d", n)
			c := &control{id: cid, versionID: id, citation: citation, norm: citation, kind: "control", order: []int{n}}
			part.controls[cid], part.citations[citation] = c, c
			controls[cid] = c
			if v.code != "fw-beta" {
				allowed[cid] = c
			}
			cosine := .95 - float64(len(chunks))/1000
			bm25 := float64((len(chunks)*37)%130 + 1)
			if n%7 == 0 {
				bm25 = 0
			}
			chunks = append(chunks, candidate{chunkID: cid * 10, controlID: cid, versionID: id, ordinal: 0, length: 9, cosine: cosine, bm25: bm25})
		}
		e.partitions[id] = part
	}
	return e, chunks, controls, allowed
}

func BenchmarkOrdinaryServing(b *testing.B) {
	e2, chunks2, controls2, allowed2 := benchFixture(2)
	e4, chunks4, controls4, _ := benchFixture(4)
	ctx := context.Background()
	caller := fakeCaller("*")
	req := Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-alpha", "fw-gamma"}}}

	b.Run("rank", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = e2.rank(chunks2, controls2)
		}
	})
	b.Run("rankFiltered", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = e2.rankFiltered(chunks2, controls2, allowed2)
		}
	})
	b.Run("rankLicensed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = e4.rankLicensed(chunks4, controls4)
		}
	})
	b.Run("Search", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = e4.Search(ctx, req, caller)
		}
	})
}

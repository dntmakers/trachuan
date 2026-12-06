package retrieval

import (
	"reflect"
	"testing"
)

func TestTaxonomyAncestorIndex_MovedCode(t *testing.T) {
	nodes := []taxonomyGraphNode{
		{id: 1, level: 1, code: "1", status: "active", path: "n1", provisionCount: 1},
		{id: 2, level: 1, code: "2", status: "active", path: "n2", provisionCount: 1},
		{id: 3, parentID: 2, level: 2, code: "2.3", status: "active", path: "n2.n3", provisionCount: 1},
		{id: 4, parentID: 3, level: 3, code: "1.1.c1", status: "active", path: "n2.n3.n4", provisionCount: 1},
	}
	got, err := taxonomyAllAncestorIndex(nodes)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2", "2.3", "1.1.c1"}
	if !reflect.DeepEqual(got["1.1.c1"], want) {
		t.Fatalf("ancestors = %v, want %v", got["1.1.c1"], want)
	}
}

func TestTaxonomyAncestorIndex_InvalidGraph(t *testing.T) {
	root := taxonomyGraphNode{id: 1, level: 1, code: "1", status: "active", path: "n1", provisionCount: 1}
	child := taxonomyGraphNode{id: 2, parentID: 1, level: 2, code: "1.1", status: "active", path: "n1.n2", provisionCount: 1}
	cases := map[string][]taxonomyGraphNode{
		"missing parent":   {child},
		"cycle":            {{id: 1, parentID: 2, level: 1, code: "1", status: "active", path: "n1"}, child},
		"wrong level":      {root, {id: 2, parentID: 1, level: 3, code: "1.1", status: "active", path: "n1.n2"}},
		"wrong root level": {{id: 1, level: 2, code: "1", status: "active", path: "n1"}},
		"wrong path":       {root, {id: 2, parentID: 1, level: 2, code: "1.1", status: "active", path: "n2"}},
		"retired parent":   {{id: 1, level: 1, code: "1", status: "retired", path: "n1"}, child},
		"duplicate id":     {root, root},
		"duplicate code":   {root, {id: 2, level: 1, code: "1", status: "active", path: "n2"}},
	}
	for name, nodes := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := taxonomyAllAncestorIndex(nodes); err == nil {
				t.Fatal("expected invalid graph error")
			}
		})
	}
}

func TestTaxonomyAncestorIndex_OnlyServedNodes(t *testing.T) {
	nodes := []taxonomyGraphNode{
		{id: 1, level: 1, code: "1", status: "active", path: "n1", provisionCount: 1},
		{id: 2, parentID: 1, level: 2, code: "1.1", status: "active", path: "n1.n2"},
		{id: 3, parentID: 1, level: 2, code: "1.2", status: "retired", path: "n1.n3", provisionCount: 1},
	}
	got, err := taxonomyAllAncestorIndex(nodes)
	if err != nil {
		t.Fatal(err)
	}
	got = servedTaxonomyAncestors(got, map[string]NodeRef{"1": {}})
	if !reflect.DeepEqual(got, map[string][]string{"1": {"1"}}) {
		t.Fatalf("index = %v", got)
	}
}

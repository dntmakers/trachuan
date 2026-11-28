package lawreview

import (
	"testing"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/retrieval"
)

func TestCheck_RejectsDuplicateClaim(t *testing.T) {
	link := knowledge.ControlLawLink{ID: "law-one", Control: knowledge.ControlKey{Code: "nist", Version: "1", Citation: "a"}, TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-5", RelationKind: "related"}
	other := link
	other.ID = "law-two"
	if _, err := Check([]knowledge.ControlLawLink{link, other}, map[string]Document{link.TargetKey: {}}); err == nil {
		t.Fatal("duplicate claim accepted")
	}
}

func TestEvaluate_ParentQuoteAndStaleOrder(t *testing.T) {
	parent := int64(1)
	nodes := []retrieval.Provision{
		{ID: 1, Identity: retrieval.Identity{Anchor: "dieu-5"}, Kind: "dieu", Text: "Article introduction.\nClause two duty."},
		{ID: 2, ParentID: &parent, Identity: retrieval.Identity{Anchor: "dieu-5/khoan-2"}, Kind: "khoan", Text: "Clause two duty."},
	}
	link := knowledge.ControlLawLink{ID: "law-one", TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-5", Quote: "Clause two duty.", Contract: 1, TargetDepends: knowledge.ProvisionDepends{NumberNorm: "1", TextSource: "source_tree", TextSHA256: knowledge.Hash(nodes[0].Text), HeadingSHA256: knowledge.Hash(""), Ancestors: []knowledge.Ancestor{}}, TargetOwnSHA256: knowledge.Hash("Article introduction.")}
	doc := Document{Present: true, TextComplete: true, NumberNorm: "1", TextSource: "source_tree", Nodes: nodes}
	_, err := Evaluate(link, doc)
	if err == nil {
		t.Fatal("child quote accepted for parent")
	}
	doc.Baseline = true
	doc.Nodes = append(doc.Nodes, retrieval.Provision{ID: 3, Identity: retrieval.Identity{Anchor: "dieu-5~2"}})
	record, err := Evaluate(link, doc)
	if err != nil || record.Outcome != knowledge.OutcomeStale || record.Reason != "2" {
		t.Fatalf("unavailable must precede ambiguity: %+v %v", record, err)
	}
	doc.Baseline = false
	record, err = Evaluate(link, doc)
	if err != nil || record.Reason != "3" {
		t.Fatalf("duplicate anchor must be ambiguous: %+v %v", record, err)
	}
}

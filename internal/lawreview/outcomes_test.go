package lawreview

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/retrieval"
)

func TestEvaluate_UnreadableHandleIsUnavailable(t *testing.T) {
	anchor := "dieu-" + strings.Repeat("a", 510)
	link := knowledge.ControlLawLink{ID: "law-one", TargetKey: "vn:vbpl:1", TargetAnchor: anchor}
	doc := Document{Present: true, TextComplete: true, Nodes: []retrieval.Provision{{ID: 1, Identity: retrieval.Identity{Anchor: anchor}}}}
	record, err := Evaluate(link, doc)
	if err != nil || record.Reason != "2" {
		t.Fatalf("unreadable handle: %+v %v", record, err)
	}
}

func TestEvaluate_SiblingsUseParentIdentity(t *testing.T) {
	first, second := int64(1), int64(2)
	nodes := []retrieval.Provision{
		{ID: 1, Identity: retrieval.Identity{Anchor: "chuong-1"}},
		{ID: 3, ParentID: &first, Identity: retrieval.Identity{Anchor: "dieu-5"}, Text: "A reviewed duty."},
		{ID: 2, Identity: retrieval.Identity{Anchor: "chuong-2"}},
		{ID: 4, ParentID: &second, Identity: retrieval.Identity{Anchor: "dieu-5~2"}},
	}
	link := knowledge.ControlLawLink{ID: "law-one", TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-5", Quote: "A reviewed duty.", Contract: 1, TargetOwnSHA256: knowledge.Hash("A reviewed duty."), TargetDepends: knowledge.ProvisionDepends{NumberNorm: "1", TextSource: "source_tree", TextSHA256: knowledge.Hash("A reviewed duty."), HeadingSHA256: knowledge.Hash(""), Ancestors: []knowledge.Ancestor{{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash("")}}}}
	doc := Document{Present: true, TextComplete: true, NumberNorm: "1", TextSource: "source_tree", Nodes: nodes}
	record, err := Evaluate(link, doc)
	if err != nil || record.Outcome != knowledge.OutcomeApplied {
		t.Fatalf("different parent treated as sibling: %+v %v", record, err)
	}
}

func TestEvaluate_ClauseAndDependencies(t *testing.T) {
	parent := int64(1)
	nodes := []retrieval.Provision{
		{ID: 1, Identity: retrieval.Identity{Anchor: "dieu-5"}, Kind: "dieu", Heading: "Article heading", Text: "Introduction. Clause two duty."},
		{ID: 2, ParentID: &parent, Identity: retrieval.Identity{Anchor: "dieu-5/khoan-2"}, Kind: "khoan", Text: "Clause two duty."},
	}
	link := knowledge.ControlLawLink{ID: "law-one", TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-5/khoan-2", Quote: "Clause two duty.", Contract: 1, TargetOwnSHA256: knowledge.Hash("Clause two duty."), TargetDepends: knowledge.ProvisionDepends{NumberNorm: "1", TextSource: "source_tree", TextSHA256: knowledge.Hash("Clause two duty."), HeadingSHA256: knowledge.Hash(""), Ancestors: []knowledge.Ancestor{{Anchor: "dieu-5", HeadingSHA256: knowledge.Hash("Article heading")}}}}
	doc := Document{Present: true, TextComplete: true, NumberNorm: "1", TextSource: "source_tree", Nodes: nodes}
	record, err := Evaluate(link, doc)
	if err != nil || record.Outcome != knowledge.OutcomeApplied {
		t.Fatalf("clause quote rejected: %+v %v", record, err)
	}
	doc.Nodes[0].Heading = "Changed heading"
	record, err = Evaluate(link, doc)
	if err != nil || record.Reason != "4" {
		t.Fatalf("changed ancestor heading: %+v %v", record, err)
	}
	doc.Nodes = append(doc.Nodes, retrieval.Provision{ID: 3, Identity: retrieval.Identity{Anchor: "dieu-5~2"}})
	record, err = Evaluate(link, doc)
	if err != nil || record.Reason != "3" {
		t.Fatalf("ambiguous ancestor: %+v %v", record, err)
	}
	doc.TextComplete = false
	record, err = Evaluate(link, doc)
	if err != nil || record.Reason != "2" {
		t.Fatalf("incomplete document: %+v %v", record, err)
	}
}

func TestEvaluate_AmbiguousReconstruction(t *testing.T) {
	parent := int64(1)
	doc := Document{Present: true, TextComplete: true, Nodes: []retrieval.Provision{
		{ID: 1, Identity: retrieval.Identity{Anchor: "dieu-5"}, Text: "Repeated duty. Repeated duty."},
		{ID: 2, ParentID: &parent, Identity: retrieval.Identity{Anchor: "dieu-5/khoan-1"}, Text: "Repeated duty."},
	}}
	record, err := Evaluate(knowledge.ControlLawLink{ID: "law-one", TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-5"}, doc)
	if err != nil || record.Reason != "3" {
		t.Fatalf("ambiguous reconstruction: %+v %v", record, err)
	}
}

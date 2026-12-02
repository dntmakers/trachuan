package linkcheck

import (
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/retrieval"
)

func projectLawDoc(t *testing.T, key, anchor string, doc lawreview.Document) lawinput.ProjectedTarget {
	t.Helper()
	pt := lawinput.ProjectedTarget{
		DocumentKey: key,
		Anchor:      anchor,
		Document: lawinput.ProjectedDocument{
			Present:        doc.Present,
			NumberNorm:     doc.NumberNorm,
			TextSource:     doc.TextSource,
			TextComplete:   doc.TextComplete,
			BaselineServed: doc.Baseline,
		},
		Ancestors: []lawinput.ProjectedAncestor{},
	}
	if !doc.Present {
		return pt
	}
	resolved, err := lawreview.NewAnchorTree(doc).Resolve(anchor)
	if err != nil {
		t.Fatalf("Resolve(%s): %v", anchor, err)
	}
	if !resolved.Present {
		return pt
	}
	proj, ok := doc.Projections[anchor]
	if !ok {
		own, gaps := retrieval.OwnText(doc.Nodes, resolved.Provision)
		proj = lawreview.Projection{Text: own, Ambiguous: len(gaps) != 0}
	}
	ancestors := make([]lawinput.ProjectedAncestor, len(resolved.Ancestors))
	for i, a := range resolved.Ancestors {
		ancestors[i] = lawinput.ProjectedAncestor{Anchor: a.Anchor, Heading: a.Heading, Ambiguous: a.Ambiguous}
	}
	pt.Present = true
	pt.Text = resolved.Provision.Text
	pt.Heading = resolved.Provision.Heading
	pt.Ancestors = ancestors
	pt.TargetAmbiguous = resolved.AnchorAmbiguous
	pt.AnchorAmbiguous = resolved.AnyAnchorAmbiguous()
	pt.OwnText = proj.Text
	pt.OwnTextAmbiguous = proj.Ambiguous
	return pt
}

func TestCheck_AgreesWithLawReviewOnEveryLawSideOutcome(t *testing.T) {
	versions := []VersionKey{{Code: "fw-a", Version: "1"}}
	controls, err := NewControls([]ArtifactControl{
		{Code: "fw-a", Version: "1", Citation: "A.1", Kind: "control", Ordinal: 0, Status: "active", Title: "Title"},
	}, versions)
	if err != nil {
		t.Fatalf("NewControls: %v", err)
	}
	controlKey := knowledge.ControlKey{Code: "fw-a", Version: "1", Citation: "A.1"}
	_, controlSHA, _ := controls.Lookup(controlKey)

	p1, p2 := int64(1), int64(2)
	makeDoc := func() lawreview.Document {
		return lawreview.Document{
			Present:      true,
			TextComplete: true,
			NumberNorm:   "1",
			TextSource:   "source_tree",
			Nodes: []retrieval.Provision{
				{ID: 1, Identity: retrieval.Identity{Anchor: "chuong-1"}, Kind: "chuong", Heading: "Chapter One"},
				{ID: 2, ParentID: &p1, Identity: retrieval.Identity{Anchor: "dieu-5"}, Kind: "dieu", Heading: "Article Five", Text: "Article introduction.\nClause two duty."},
				{ID: 3, ParentID: &p2, Identity: retrieval.Identity{Anchor: "dieu-5/khoan-2"}, Kind: "khoan", Text: "Clause two duty."},
			},
		}
	}
	makeLink := func() knowledge.ControlLawLink {
		return knowledge.ControlLawLink{
			ID:           "law-agree",
			Control:      controlKey,
			TargetKey:    "vn:vbpl:1",
			TargetAnchor: "dieu-5",
			RelationKind: "related",
			Quote:        "Article introduction.",
			Contract:     knowledge.ContractVersion,
			TargetDepends: knowledge.ProvisionDepends{
				NumberNorm:    "1",
				TextSource:    "source_tree",
				TextSHA256:    knowledge.Hash("Article introduction.\nClause two duty."),
				HeadingSHA256: knowledge.Hash("Article Five"),
				Ancestors:     []knowledge.Ancestor{{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash("Chapter One")}},
			},
			TargetOwnSHA256: knowledge.Hash("Article introduction."),
			ControlSHA256:   controlSHA,
		}
	}

	tests := []struct {
		name string
		edit func(*knowledge.ControlLawLink, *lawreview.Document)
	}{
		{name: "applied"},
		{name: "document absent", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) { *d = lawreview.Document{} }},
		{name: "incomplete", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) { d.TextComplete = false }},
		{name: "baseline", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) { d.Baseline = true }},
		{name: "unreadable handle", edit: func(l *knowledge.ControlLawLink, d *lawreview.Document) {
			longAnchor := "dieu-" + strings.Repeat("1", 510)
			l.TargetAnchor = longAnchor
			d.Nodes[1].Identity.Anchor = longAnchor
		}},
		{name: "target absent", edit: func(l *knowledge.ControlLawLink, _ *lawreview.Document) { l.TargetAnchor = "dieu-99" }},
		{name: "target anchor ambiguous", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) {
			d.Nodes = append(d.Nodes, retrieval.Provision{ID: 4, ParentID: &p1, Identity: retrieval.Identity{Anchor: "dieu-5~2"}})
		}},
		{name: "ancestor anchor ambiguous", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) {
			d.Nodes = append(d.Nodes, retrieval.Provision{ID: 4, Identity: retrieval.Identity{Anchor: "chuong-1~2"}})
		}},
		{name: "own text ambiguous", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) {
			d.Nodes[1].Text = "Repeated duty. Repeated duty."
			d.Nodes[2].Text = "Repeated duty."
		}},
		{name: "contract mismatch", edit: func(l *knowledge.ControlLawLink, _ *lawreview.Document) { l.Contract = 2 }},
		{name: "number_norm mismatch", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) { d.NumberNorm = "2" }},
		{name: "text_source mismatch", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) { d.TextSource = "ocr" }},
		{name: "text_sha256 mismatch", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) {
			d.Nodes[1].Text = "Article introduction changed.\nClause two duty."
		}},
		{name: "heading_sha256 mismatch", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) {
			d.Nodes[1].Heading = "Changed Article"
		}},
		{name: "ancestor heading mismatch", edit: func(_ *knowledge.ControlLawLink, d *lawreview.Document) {
			d.Nodes[0].Heading = "Changed Chapter"
		}},
		{name: "target_own_sha256 mismatch", edit: func(l *knowledge.ControlLawLink, _ *lawreview.Document) {
			l.TargetOwnSHA256 = knowledge.Hash("other")
		}},
		{name: "quote not in own text error", edit: func(l *knowledge.ControlLawLink, _ *lawreview.Document) {
			l.Quote = "Clause two duty."
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			link := makeLink()
			doc := makeDoc()
			if tc.edit != nil {
				tc.edit(&link, &doc)
			}
			lawRecords, lawErr := lawreview.Check([]knowledge.ControlLawLink{link}, map[string]lawreview.Document{link.TargetKey: doc})
			projected := projectLawDoc(t, link.TargetKey, link.TargetAnchor, doc)
			res, lcErr := Check(
				map[string][]knowledge.ControlLawLink{"vn": {link}},
				controls,
				map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{projected}}},
			)
			if (lawErr != nil) != (lcErr != nil) {
				t.Fatalf("error mismatch: lawreview=%v linkcheck=%v", lawErr, lcErr)
			}
			if lawErr != nil {
				return
			}
			if !reflect.DeepEqual(res.Records, lawRecords) {
				t.Fatalf("records mismatch:\nlinkcheck: %+v\nlawreview: %+v", res.Records, lawRecords)
			}
		})
	}
}

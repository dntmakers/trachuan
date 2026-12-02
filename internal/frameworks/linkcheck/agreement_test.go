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
		Ancestors:   []lawinput.ProjectedAncestor{},
	}
	if doc.Present {
		pt.Document = lawinput.ProjectedDocument{
			Present:          true,
			NumberNorm:       doc.NumberNorm,
			TextSource:       doc.TextSource,
			TextComplete:     doc.TextComplete,
			BaselineServed:   doc.Baseline,
			StatusClass:      doc.StatusClass,
			StatusBasis:      doc.StatusBasis,
			IsCurrent:        doc.IsCurrent,
			ValidityConflict: doc.ValidityConflict,
		}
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
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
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
		name        string
		edit        func(*[]knowledge.ControlLawLink, *lawreview.Document, *bool)
		wantLawErr  string
		wantLinkErr string
		wantOutcome string
		wantReason  string
	}{
		{name: "applied", wantOutcome: knowledge.OutcomeApplied},
		{
			name: "document expired still applied",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.StatusClass = "expired"
				d.IsCurrent = false
			},
			wantOutcome: knowledge.OutcomeApplied,
		},
		{
			name: "document validity conflict still applied",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.ValidityConflict = true
			},
			wantOutcome: knowledge.OutcomeApplied,
		},
		{
			name:        "document absent",
			edit:        func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) { *d = lawreview.Document{} },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name:        "incomplete",
			edit:        func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) { d.TextComplete = false },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name:        "baseline",
			edit:        func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) { d.Baseline = true },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name: "unreadable handle",
			edit: func(links *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				longAnchor := "dieu-" + strings.Repeat("1", 510)
				(*links)[0].TargetAnchor = longAnchor
				d.Nodes[1].Identity.Anchor = longAnchor
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name: "target absent",
			edit: func(links *[]knowledge.ControlLawLink, _ *lawreview.Document, _ *bool) {
				(*links)[0].TargetAnchor = "dieu-99"
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name: "target anchor ambiguous",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.Nodes = append(d.Nodes, retrieval.Provision{ID: 4, ParentID: &p1, Identity: retrieval.Identity{Anchor: "dieu-5~2"}})
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "3",
		},
		{
			name: "ancestor anchor ambiguous",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.Nodes = append(d.Nodes, retrieval.Provision{ID: 4, Identity: retrieval.Identity{Anchor: "chuong-1~2"}})
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "3",
		},
		{
			name: "own text ambiguous",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.Nodes[1].Text = "Repeated duty. Repeated duty."
				d.Nodes[2].Text = "Repeated duty."
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "3",
		},
		{
			name:        "contract mismatch",
			edit:        func(links *[]knowledge.ControlLawLink, _ *lawreview.Document, _ *bool) { (*links)[0].Contract = 2 },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name:        "number_norm mismatch",
			edit:        func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) { d.NumberNorm = "2" },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name:        "text_source mismatch",
			edit:        func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) { d.TextSource = "ocr" },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "text_sha256 mismatch",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.Nodes[1].Text = "Article introduction changed.\nClause two duty."
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "heading_sha256 mismatch",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.Nodes[1].Heading = "Changed Article"
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "ancestor heading mismatch",
			edit: func(_ *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				d.Nodes[0].Heading = "Changed Chapter"
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "ancestor chain differs only by anchor",
			edit: func(links *[]knowledge.ControlLawLink, _ *lawreview.Document, _ *bool) {
				(*links)[0].TargetDepends.Ancestors = []knowledge.Ancestor{
					{Anchor: "chuong-2", HeadingSHA256: knowledge.Hash("Chapter One")},
				}
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "ancestor chain differs by count with equal headings",
			edit: func(links *[]knowledge.ControlLawLink, d *lawreview.Document, _ *bool) {
				p0 := int64(10)
				d.Nodes = append([]retrieval.Provision{
					{ID: 10, Identity: retrieval.Identity{Anchor: "phan-1"}, Kind: "phan", Heading: "Chapter One"},
				}, d.Nodes...)
				d.Nodes[1].ParentID = &p0
				(*links)[0].TargetDepends.Ancestors = []knowledge.Ancestor{
					{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash("Chapter One")},
				}
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "target_own_sha256 mismatch",
			edit: func(links *[]knowledge.ControlLawLink, _ *lawreview.Document, _ *bool) {
				(*links)[0].TargetOwnSHA256 = knowledge.Hash("other")
			},
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name: "quote not in own text error",
			edit: func(links *[]knowledge.ControlLawLink, _ *lawreview.Document, _ *bool) {
				(*links)[0].Quote = "Clause two duty."
			},
			wantLawErr:  "quote is not in target own text",
			wantLinkErr: "quote is not in target own text",
		},
		{
			name: "duplicate claim error",
			edit: func(links *[]knowledge.ControlLawLink, _ *lawreview.Document, _ *bool) {
				second := (*links)[0]
				second.ID = "law-agree-2"
				*links = append(*links, second)
			},
			wantLawErr:  "duplicate control-law claim",
			wantLinkErr: "duplicate control-law claim",
		},
		{
			name: "target not frozen error",
			edit: func(_ *[]knowledge.ControlLawLink, _ *lawreview.Document, omitFrozen *bool) {
				*omitFrozen = true
			},
			wantLawErr:  "not frozen",
			wantLinkErr: "missing from projection",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			links := []knowledge.ControlLawLink{makeLink()}
			doc := makeDoc()
			omitFrozen := false
			if tc.edit != nil {
				tc.edit(&links, &doc, &omitFrozen)
			}
			docs := map[string]lawreview.Document{}
			targets := []lawinput.ProjectedTarget{}
			if !omitFrozen {
				docs[links[0].TargetKey] = doc
				targets = append(targets, projectLawDoc(t, links[0].TargetKey, links[0].TargetAnchor, doc))
			}

			lawRecords, lawErr := lawreview.Check(links, docs)
			res, lcErr := Check(
				map[string][]knowledge.ControlLawLink{"vn": links},
				controls,
				map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: targets}},
			)
			if tc.wantLawErr != "" || tc.wantLinkErr != "" {
				if lawErr == nil || !strings.Contains(lawErr.Error(), tc.wantLawErr) {
					t.Fatalf("lawreview err = %v, want substring %q", lawErr, tc.wantLawErr)
				}
				if lcErr == nil || !strings.Contains(lcErr.Error(), tc.wantLinkErr) {
					t.Fatalf("linkcheck err = %v, want substring %q", lcErr, tc.wantLinkErr)
				}
				return
			}
			if lawErr != nil || lcErr != nil {
				t.Fatalf("unexpected error: lawreview=%v linkcheck=%v", lawErr, lcErr)
			}
			if !reflect.DeepEqual(res.Records, lawRecords) {
				t.Fatalf("records mismatch:\nlinkcheck: %+v\nlawreview: %+v", res.Records, lawRecords)
			}
			if len(res.Records) != 1 || res.Records[0].Outcome != tc.wantOutcome || res.Records[0].Reason != tc.wantReason {
				t.Fatalf("got (%+v), want outcome=%s reason=%s", res.Records, tc.wantOutcome, tc.wantReason)
			}
		})
	}
}

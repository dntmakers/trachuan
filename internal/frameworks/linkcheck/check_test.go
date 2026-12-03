package linkcheck

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
)

type fixture struct {
	controls Controls
	target   lawinput.ProjectedTarget
	link     knowledge.ControlLawLink
}

func makeFixture(t *testing.T) fixture {
	t.Helper()
	versions := []VersionKey{
		{Code: "fw-a", Version: "1"},
		{Code: "fw-empty", Version: "1"},
	}
	controls, err := NewControls([]ArtifactControl{
		{Code: "fw-a", Version: "1", Citation: "A", Kind: "group", Ordinal: 0, Status: "active", Title: "Secret group title"},
		{Code: "fw-a", Version: "1", Citation: "A.1", Kind: "control", Parent: strPtr("A"), Ordinal: 1, Status: "active", Title: "Secret control title"},
	}, versions)
	if err != nil {
		t.Fatalf("NewControls: %v", err)
	}
	key := knowledge.ControlKey{Code: "fw-a", Version: "1", Citation: "A.1"}
	_, controlSHA, ok := controls.Lookup(key)
	if !ok {
		t.Fatal("missing fixture control")
	}
	text := "Article introduction for secret review.\nClause two duty."
	own := "Article introduction for secret review."
	heading := "Secret article heading"
	ancHeading := "Secret chapter heading"
	target := lawinput.ProjectedTarget{
		DocumentKey: "vn:vbpl:1",
		Anchor:      "dieu-5",
		Document: lawinput.ProjectedDocument{
			Present:          true,
			NumberNorm:       "09/2020/tt-nhnn",
			TextSource:       "source_tree",
			TextComplete:     true,
			BaselineServed:   false,
			StatusClass:      "in_force",
			StatusBasis:      "source_status",
			IsCurrent:        true,
			ValidityConflict: false,
		},
		Present:   true,
		Text:      text,
		Heading:   heading,
		Ancestors: []lawinput.ProjectedAncestor{{Anchor: "chuong-1", Heading: ancHeading}},
		OwnText:   own,
	}
	link := knowledge.ControlLawLink{
		ID:           "link-001",
		Control:      key,
		TargetKey:    "vn:vbpl:1",
		TargetAnchor: "dieu-5",
		RelationKind: "related",
		Quote:        "introduction for secret review",
		Contract:     knowledge.ContractVersion,
		TargetDepends: knowledge.ProvisionDepends{
			NumberNorm:    "09/2020/tt-nhnn",
			TextSource:    "source_tree",
			TextSHA256:    knowledge.Hash(text),
			HeadingSHA256: knowledge.Hash(heading),
			Ancestors:     []knowledge.Ancestor{{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash(ancHeading)}},
		},
		TargetOwnSHA256: knowledge.Hash(own),
		ControlSHA256:   controlSHA,
	}
	return fixture{controls: controls, target: target, link: link}
}

func TestCheck_AppliedEdgeFacts(t *testing.T) {
	f := makeFixture(t)
	res, err := Check(
		map[string][]knowledge.ControlLawLink{"vn": {f.link}},
		f.controls,
		map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}}},
	)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	wantRecords := []knowledge.Record{{
		ID:        "link-001",
		Kind:      "control_law_link",
		TargetKey: "vn:vbpl:1",
		Outcome:   knowledge.OutcomeApplied,
	}}
	wantEdges := []AdmittedEdge{{
		EntryID:     "link-001",
		Control:     f.link.Control,
		LawCountry:  "vn",
		DocumentKey: "vn:vbpl:1",
		Anchor:      "dieu-5",
		Relation:    "related",
		Quote:       f.link.Quote,
	}}
	if !reflect.DeepEqual(res.Records, wantRecords) {
		t.Fatalf("records = %+v, want %+v", res.Records, wantRecords)
	}
	if len(res.Stale) != 0 {
		t.Fatalf("stale = %+v, want empty", res.Stale)
	}
	if !reflect.DeepEqual(res.Edges, wantEdges) {
		t.Fatalf("edges = %+v, want %+v", res.Edges, wantEdges)
	}
}

func TestCheck_StatusAndDatesDoNotMakeLawUnavailable(t *testing.T) {
	f := makeFixture(t)
	f.target.Document.StatusClass = "expired"
	f.target.Document.IsCurrent = false
	f.target.Document.ValidityConflict = true
	res, err := Check(
		map[string][]knowledge.ControlLawLink{"vn": {f.link}},
		f.controls,
		map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}}},
	)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(res.Records) != 1 || res.Records[0].Outcome != knowledge.OutcomeApplied || len(res.Edges) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestCheck_StaleReasonsAndPrecedence(t *testing.T) {
	otherHash := knowledge.Hash("different value")
	tests := []struct {
		name               string
		editLink           func(*knowledge.ControlLawLink)
		editTarget         func(*lawinput.ProjectedTarget)
		wantReason         int
		wantVersionPresent bool
	}{
		{
			name:               "reason 1 control absent version present",
			editLink:           func(l *knowledge.ControlLawLink) { l.Control.Citation = "A.99" },
			wantReason:         StaleControlAbsent,
			wantVersionPresent: true,
		},
		{
			name: "reason 1 control absent empty version present",
			editLink: func(l *knowledge.ControlLawLink) {
				l.Control = knowledge.ControlKey{Code: "fw-empty", Version: "1", Citation: "E.1"}
			},
			wantReason:         StaleControlAbsent,
			wantVersionPresent: true,
		},
		{
			name: "reason 1 control absent version absent",
			editLink: func(l *knowledge.ControlLawLink) {
				l.Control = knowledge.ControlKey{Code: "fw-missing", Version: "9", Citation: "M.1"}
			},
			wantReason:         StaleControlAbsent,
			wantVersionPresent: false,
		},
		{
			name: "reason 2 document absent",
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Document = lawinput.ProjectedDocument{Present: false}
				pt.Present = false
				pt.Text = ""
				pt.Heading = ""
				pt.Ancestors = nil
				pt.OwnText = ""
			},
			wantReason:         StaleLawUnavailable,
			wantVersionPresent: true,
		},
		{
			name:               "reason 2 document incomplete",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Document.TextComplete = false },
			wantReason:         StaleLawUnavailable,
			wantVersionPresent: true,
		},
		{
			name:               "reason 2 document baseline served",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Document.BaselineServed = true },
			wantReason:         StaleLawUnavailable,
			wantVersionPresent: true,
		},
		{
			name: "reason 2 target provision absent",
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Present = false
				pt.Text = ""
				pt.Heading = ""
				pt.Ancestors = nil
				pt.OwnText = ""
			},
			wantReason:         StaleLawUnavailable,
			wantVersionPresent: true,
		},
		{
			name: "reason 2 unreadable handle length",
			editLink: func(l *knowledge.ControlLawLink) {
				l.TargetAnchor = "dieu-" + strings.Repeat("1", 510)
			},
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Anchor = "dieu-" + strings.Repeat("1", 510)
			},
			wantReason:         StaleLawUnavailable,
			wantVersionPresent: true,
		},
		{
			name: "reason 3 target anchor ambiguous",
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.TargetAmbiguous = true
				pt.AnchorAmbiguous = true
			},
			wantReason:         StaleLawAmbiguous,
			wantVersionPresent: true,
		},
		{
			name: "reason 3 ancestor anchor ambiguous",
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Ancestors[0].Ambiguous = true
				pt.AnchorAmbiguous = true
			},
			wantReason:         StaleLawAmbiguous,
			wantVersionPresent: true,
		},
		{
			name:               "reason 3 own text ambiguous",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.OwnTextAmbiguous = true },
			wantReason:         StaleLawAmbiguous,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 contract mismatch",
			editLink:           func(l *knowledge.ControlLawLink) { l.Contract = 2 },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 number_norm mismatch",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Document.NumberNorm = "10/2020/tt-nhnn" },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 text_source mismatch",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Document.TextSource = "ocr" },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 text_sha256 mismatch",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Text = "changed text" },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 heading_sha256 mismatch",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Heading = "changed heading" },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 ancestor heading mismatch",
			editTarget:         func(pt *lawinput.ProjectedTarget) { pt.Ancestors[0].Heading = "changed chapter" },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 target_own_sha256 mismatch",
			editLink:           func(l *knowledge.ControlLawLink) { l.TargetOwnSHA256 = otherHash },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name:               "reason 4 control_sha256 mismatch",
			editLink:           func(l *knowledge.ControlLawLink) { l.ControlSHA256 = otherHash },
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name: "reason 4 control_sha256 mismatch precedes quote check",
			editLink: func(l *knowledge.ControlLawLink) {
				l.ControlSHA256 = otherHash
				l.Quote = "quote absent from own text"
			},
			wantReason:         StaleDependencyChanged,
			wantVersionPresent: true,
		},
		{
			name: "precedence 1 over 2 3 4",
			editLink: func(l *knowledge.ControlLawLink) {
				l.Control.Citation = "A.99"
				l.ControlSHA256 = otherHash
				l.TargetOwnSHA256 = otherHash
			},
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Document.BaselineServed = true
				pt.TargetAmbiguous = true
				pt.AnchorAmbiguous = true
				pt.OwnTextAmbiguous = true
			},
			wantReason:         StaleControlAbsent,
			wantVersionPresent: true,
		},
		{
			name: "precedence 2 over 3 4",
			editLink: func(l *knowledge.ControlLawLink) {
				l.ControlSHA256 = otherHash
				l.TargetOwnSHA256 = otherHash
			},
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Document.TextComplete = false
				pt.TargetAmbiguous = true
				pt.AnchorAmbiguous = true
				pt.OwnTextAmbiguous = true
			},
			wantReason:         StaleLawUnavailable,
			wantVersionPresent: true,
		},
		{
			name: "precedence 3 over 4",
			editLink: func(l *knowledge.ControlLawLink) {
				l.ControlSHA256 = otherHash
				l.TargetOwnSHA256 = otherHash
			},
			editTarget: func(pt *lawinput.ProjectedTarget) {
				pt.Ancestors[0].Ambiguous = true
				pt.AnchorAmbiguous = true
			},
			wantReason:         StaleLawAmbiguous,
			wantVersionPresent: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFixture(t)
			link := f.link
			link.TargetDepends.Ancestors = slices.Clone(f.link.TargetDepends.Ancestors)
			target := f.target
			target.Ancestors = slices.Clone(f.target.Ancestors)
			if tc.editLink != nil {
				tc.editLink(&link)
			}
			if tc.editTarget != nil {
				tc.editTarget(&target)
			}
			res, err := Check(
				map[string][]knowledge.ControlLawLink{"vn": {link}},
				f.controls,
				map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{target}}},
			)
			if err != nil {
				t.Fatalf("Check: %v", err)
			}
			if len(res.Edges) != 0 {
				t.Fatalf("stale entry produced edge: %+v", res.Edges)
			}
			wantReasonStr := string(rune('0' + tc.wantReason))
			if len(res.Records) != 1 || res.Records[0].Outcome != knowledge.OutcomeStale || res.Records[0].Reason != wantReasonStr {
				t.Fatalf("records = %+v, want stale %s", res.Records, wantReasonStr)
			}
			wantStale := []StaleEntry{{
				ID:             link.ID,
				Reason:         tc.wantReason,
				Version:        VersionKey{Code: link.Control.Code, Version: link.Control.Version},
				VersionPresent: tc.wantVersionPresent,
			}}
			if !reflect.DeepEqual(res.Stale, wantStale) {
				t.Fatalf("stale = %+v, want %+v", res.Stale, wantStale)
			}
		})
	}
}

func TestCheck_ChildQuoteRefusedForParentAndAcceptedOnChild(t *testing.T) {
	f := makeFixture(t)
	parentLink := f.link
	parentLink.Quote = "Clause two duty."
	_, err := Check(
		map[string][]knowledge.ControlLawLink{"vn": {parentLink}},
		f.controls,
		map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}}},
	)
	if err == nil {
		t.Fatal("child-only quote accepted for parent")
	}
	for _, secret := range []string{parentLink.Quote, f.target.OwnText, f.target.Heading, "Secret control title"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked %q: %v", secret, err)
		}
	}

	childText := "Clause two duty."
	childTarget := lawinput.ProjectedTarget{
		DocumentKey: "vn:vbpl:1",
		Anchor:      "dieu-5/khoan-2",
		Document:    f.target.Document,
		Present:     true,
		Text:        childText,
		Heading:     "",
		Ancestors: []lawinput.ProjectedAncestor{
			{Anchor: "chuong-1", Heading: f.target.Ancestors[0].Heading},
			{Anchor: "dieu-5", Heading: f.target.Heading},
		},
		OwnText: childText,
	}
	childLink := f.link
	childLink.TargetAnchor = "dieu-5/khoan-2"
	childLink.Quote = childText
	childLink.TargetDepends = knowledge.ProvisionDepends{
		NumberNorm:    f.target.Document.NumberNorm,
		TextSource:    f.target.Document.TextSource,
		TextSHA256:    knowledge.Hash(childText),
		HeadingSHA256: knowledge.Hash(""),
		Ancestors: []knowledge.Ancestor{
			{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash(f.target.Ancestors[0].Heading)},
			{Anchor: "dieu-5", HeadingSHA256: knowledge.Hash(f.target.Heading)},
		},
	}
	childLink.TargetOwnSHA256 = knowledge.Hash(childText)

	res, err := Check(
		map[string][]knowledge.ControlLawLink{"vn": {childLink}},
		f.controls,
		map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{childTarget}}},
	)
	if err != nil {
		t.Fatalf("child quote rejected: %v", err)
	}
	if len(res.Edges) != 1 || res.Edges[0].Anchor != "dieu-5/khoan-2" || res.Edges[0].Quote != childText {
		t.Fatalf("unexpected child edges: %+v", res.Edges)
	}
}

func TestCheck_Errors(t *testing.T) {
	tests := []struct {
		name  string
		want  string
		build func(fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection)
	}{
		{
			name: "invalid entry id",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.ID = "BAD_ID"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "duplicate entry id",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				second := f.link
				second.TargetAnchor = "dieu-6"
				t2 := f.target
				t2.Anchor = "dieu-6"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link, second}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target, t2}}}
			},
		},
		{
			name: "duplicate claim",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				second := f.link
				second.ID = "link-002"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link, second}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid control key",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Control.Code = "BAD"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "wrong country prefix on document key",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetKey = "sg:law:1"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "fragment in target document key",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetKey = "vn:vbpl:1#dieu-5"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "suffixed anchor in entry",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetAnchor = "dieu-5~2"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid relation kind",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.RelationKind = "cites"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "quote too short",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Quote = "short"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "quote too long",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Quote = strings.Repeat("a", 201)
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "quote invalid UTF-8",
			want: "invalid quote length or encoding",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Quote = "valid prefix " + string([]byte{0xff, 0xfe})
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "quote contains NUL",
			want: "invalid quote length or encoding",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Quote = "valid prefix\x00suffix"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "non-positive contract",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Contract = 0
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "number_norm invalid UTF-8",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.NumberNorm = string([]byte{0xff, 0xfe})
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "number_norm contains NUL",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.NumberNorm = "09\x00/2020"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid text source",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.TextSource = "unknown"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid text_sha256 format",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.TextSHA256 = "not-a-hash"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid heading_sha256 format",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.HeadingSHA256 = "not-a-hash"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid ancestor heading_sha256 format",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.Ancestors = []knowledge.Ancestor{{Anchor: "chuong-1", HeadingSHA256: "not-a-hash"}}
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid target_own_sha256 format",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetOwnSHA256 = "not-a-hash"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid control_sha256 format",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.ControlSHA256 = "not-a-hash"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "suffixed ancestor anchor",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetDepends.Ancestors = []knowledge.Ancestor{{Anchor: "chuong-1~2", HeadingSHA256: knowledge.Hash("x")}}
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "country missing projection",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{}
			},
		},
		{
			name: "target missing from projection even when control absent",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Control.Citation = "A.99"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{}}}
			},
		},
		{
			name: "invalid link country key",
			want: "invalid link country",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"VN": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "invalid law country key",
			want: "invalid law country",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"VN": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "unused invalid country projection refused",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{
					"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}},
					"zz": {Version: 99},
				}
			},
		},
		{
			name: "projection target country prefix mismatch",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{
					"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}},
					"zz": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}},
				}
			},
		},
		{
			name: "unsupported projection version",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 2, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "duplicate target in projection",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target, f.target}}}
			},
		},
		{
			name: "present document with empty text_source in projection",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.target.Document.TextSource = ""
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "ancestors in leaf-to-root order in projection",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.TargetAnchor = "dieu-5/khoan-2/diem-a"
				f.target.Anchor = "dieu-5/khoan-2/diem-a"
				f.target.Ancestors = []lawinput.ProjectedAncestor{
					{Anchor: "dieu-5/khoan-2", Heading: "K2"},
					{Anchor: "dieu-5", Heading: "D5"},
				}
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "target ambiguity contradicts same anchor as ancestor of another target",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				child := f.target
				child.Anchor = "dieu-5/khoan-2"
				child.Ancestors = []lawinput.ProjectedAncestor{
					{Anchor: "chuong-1", Heading: f.target.Ancestors[0].Heading, Ambiguous: false},
					{Anchor: "dieu-5", Heading: f.target.Heading, Ambiguous: true},
				}
				child.AnchorAmbiguous = true
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target, child}}}
			},
		},
		{
			name: "inconsistent document facts across targets of one document",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				second := f.target
				second.Anchor = "dieu-6"
				second.Document.NumberNorm = "different"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target, second}}}
			},
		},
		{
			name: "contradictory ambiguity flags in projection",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.target.TargetAmbiguous = true
				f.target.AnchorAmbiguous = false
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
		{
			name: "quote not in own text",
			build: func(f fixture) (map[string][]knowledge.ControlLawLink, map[string]lawinput.Projection) {
				f.link.Quote = "absent secret quote text"
				return map[string][]knowledge.ControlLawLink{"vn": {f.link}}, map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{f.target}}}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFixture(t)
			links, law := tc.build(f)
			_, err := Check(links, f.controls, law)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: got %v, want error containing %q", tc.name, err, tc.want)
			}
			for _, secret := range []string{"introduction for secret review", "absent secret quote text", "Secret control title", "Secret article heading", "Secret chapter heading"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked %q: %v", secret, err)
				}
			}
		})
	}
}

func TestCheck_NonHardcodedCountryKeyAndUnusedCountry(t *testing.T) {
	f := makeFixture(t)
	res, err := Check(
		map[string][]knowledge.ControlLawLink{"vn": {f.link}, "zz": {}},
		f.controls,
		map[string]lawinput.Projection{
			"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}},
			"sg": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{}},
		},
	)
	if err != nil {
		t.Fatalf("empty country slice or unused valid projection rejected: %v", err)
	}
	if len(res.Edges) != 1 {
		t.Fatalf("unexpected edges: %+v", res.Edges)
	}

	otherLink := f.link
	otherLink.TargetKey = "zz:law:1"
	_, err = Check(
		map[string][]knowledge.ControlLawLink{"zz": {otherLink}},
		f.controls,
		map[string]lawinput.Projection{"zz": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{}}},
	)
	if err == nil || !strings.Contains(err.Error(), "missing from projection") {
		t.Fatalf("expected missing-target error for non-vn country key, got %v", err)
	}
}

func TestCheck_DeterministicJSONAcrossInputOrders(t *testing.T) {
	versions := []VersionKey{
		{Code: "fw-a", Version: "1"},
		{Code: "fw-b", Version: "1"},
	}
	artControls := []ArtifactControl{
		{Code: "fw-a", Version: "1", Citation: "A", Kind: "group", Ordinal: 0, Status: "active"},
		{Code: "fw-a", Version: "1", Citation: "A.1", Kind: "control", Parent: strPtr("A"), Ordinal: 1, Status: "active", Title: "Title A1"},
		{Code: "fw-b", Version: "1", Citation: "B.1", Kind: "control", Ordinal: 0, Status: "active", Title: "Title B1"},
	}
	controlsA, err := NewControls(artControls, versions)
	if err != nil {
		t.Fatalf("NewControls A: %v", err)
	}
	revControls := slices.Clone(artControls)
	slices.Reverse(revControls)
	revVersions := slices.Clone(versions)
	slices.Reverse(revVersions)
	controlsB, err := NewControls(revControls, revVersions)
	if err != nil {
		t.Fatalf("NewControls B: %v", err)
	}

	_, shaA1, _ := controlsA.Lookup(knowledge.ControlKey{Code: "fw-a", Version: "1", Citation: "A.1"})
	_, shaB1, _ := controlsA.Lookup(knowledge.ControlKey{Code: "fw-b", Version: "1", Citation: "B.1"})

	t1 := lawinput.ProjectedTarget{
		DocumentKey: "vn:vbpl:1",
		Anchor:      "dieu-1",
		Document: lawinput.ProjectedDocument{
			Present:      true,
			NumberNorm:   "1",
			TextSource:   "source_tree",
			TextComplete: true,
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
		},
		Present:   true,
		Text:      "First article duty text.",
		Heading:   "H1",
		Ancestors: []lawinput.ProjectedAncestor{},
		OwnText:   "First article duty text.",
	}
	t2 := lawinput.ProjectedTarget{
		DocumentKey: "vn:vbpl:2",
		Anchor:      "dieu-2",
		Document: lawinput.ProjectedDocument{
			Present:      true,
			NumberNorm:   "2",
			TextSource:   "source_tree",
			TextComplete: true,
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
		},
		Present:   true,
		Text:      "Second article duty text.",
		Heading:   "H2",
		Ancestors: []lawinput.ProjectedAncestor{},
		OwnText:   "Second article duty text.",
	}
	t3 := lawinput.ProjectedTarget{
		DocumentKey: "vn:vbpl:3",
		Anchor:      "dieu-3",
		Document: lawinput.ProjectedDocument{
			Present:      true,
			NumberNorm:   "3",
			TextSource:   "source_tree",
			TextComplete: false,
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
		},
		Present:   true,
		Text:      "Third article duty text.",
		Heading:   "H3",
		Ancestors: []lawinput.ProjectedAncestor{},
		OwnText:   "Third article duty text.",
	}

	links := []knowledge.ControlLawLink{
		{
			ID:              "link-d",
			Control:         knowledge.ControlKey{Code: "fw-z", Version: "1", Citation: "Z.1"},
			TargetKey:       "vn:vbpl:1",
			TargetAnchor:    "dieu-1",
			RelationKind:    "related",
			Quote:           "First article duty",
			Contract:        1,
			TargetDepends:   knowledge.ProvisionDepends{NumberNorm: "1", TextSource: "source_tree", TextSHA256: knowledge.Hash(t1.Text), HeadingSHA256: knowledge.Hash(t1.Heading)},
			TargetOwnSHA256: knowledge.Hash(t1.OwnText),
			ControlSHA256:   shaA1,
		},
		{
			ID:              "link-c",
			Control:         knowledge.ControlKey{Code: "fw-a", Version: "1", Citation: "A.1"},
			TargetKey:       "vn:vbpl:1",
			TargetAnchor:    "dieu-1",
			RelationKind:    "related",
			Quote:           "First article duty",
			Contract:        1,
			TargetDepends:   knowledge.ProvisionDepends{NumberNorm: "1", TextSource: "source_tree", TextSHA256: knowledge.Hash(t1.Text), HeadingSHA256: knowledge.Hash(t1.Heading)},
			TargetOwnSHA256: knowledge.Hash(t1.OwnText),
			ControlSHA256:   shaA1,
		},
		{
			ID:              "link-b",
			Control:         knowledge.ControlKey{Code: "fw-a", Version: "1", Citation: "A.1"},
			TargetKey:       "vn:vbpl:3",
			TargetAnchor:    "dieu-3",
			RelationKind:    "related",
			Quote:           "Third article duty",
			Contract:        1,
			TargetDepends:   knowledge.ProvisionDepends{NumberNorm: "3", TextSource: "source_tree", TextSHA256: knowledge.Hash(t3.Text), HeadingSHA256: knowledge.Hash(t3.Heading)},
			TargetOwnSHA256: knowledge.Hash(t3.OwnText),
			ControlSHA256:   shaA1,
		},
		{
			ID:              "link-a",
			Control:         knowledge.ControlKey{Code: "fw-b", Version: "1", Citation: "B.1"},
			TargetKey:       "vn:vbpl:2",
			TargetAnchor:    "dieu-2",
			RelationKind:    "related",
			Quote:           "Second article duty",
			Contract:        1,
			TargetDepends:   knowledge.ProvisionDepends{NumberNorm: "2", TextSource: "source_tree", TextSHA256: knowledge.Hash(t2.Text), HeadingSHA256: knowledge.Hash(t2.Heading)},
			TargetOwnSHA256: knowledge.Hash(t2.OwnText),
			ControlSHA256:   shaB1,
		},
	}

	proj := map[string]lawinput.Projection{"vn": {Version: 1, Targets: []lawinput.ProjectedTarget{t1, t2, t3}}}
	res1, err := Check(map[string][]knowledge.ControlLawLink{"vn": links}, controlsA, proj)
	if err != nil {
		t.Fatalf("Check 1: %v", err)
	}
	gotRecordIDs := []string{res1.Records[0].ID, res1.Records[1].ID, res1.Records[2].ID, res1.Records[3].ID}
	if !reflect.DeepEqual(gotRecordIDs, []string{"link-a", "link-b", "link-c", "link-d"}) {
		t.Fatalf("record order = %v, want [link-a link-b link-c link-d]", gotRecordIDs)
	}
	gotEdgeIDs := []string{res1.Edges[0].EntryID, res1.Edges[1].EntryID}
	if !reflect.DeepEqual(gotEdgeIDs, []string{"link-c", "link-a"}) {
		t.Fatalf("edge order = %v, want [link-c link-a] (control key order opposite to entry id order)", gotEdgeIDs)
	}
	revLinks := slices.Clone(links)
	slices.Reverse(revLinks)
	res2, err := Check(map[string][]knowledge.ControlLawLink{"vn": revLinks}, controlsB, proj)
	if err != nil {
		t.Fatalf("Check 2: %v", err)
	}
	j1, err := json.Marshal(res1)
	if err != nil {
		t.Fatalf("marshal 1: %v", err)
	}
	j2, err := json.Marshal(res2)
	if err != nil {
		t.Fatalf("marshal 2: %v", err)
	}
	if !bytes.Equal(j1, j2) {
		t.Fatalf("JSON differed:\n1: %s\n2: %s", j1, j2)
	}
}

func TestCheck_EmptyInputsJSON(t *testing.T) {
	res, err := Check(nil, Controls{}, nil)
	if err != nil {
		t.Fatalf("Check empty: %v", err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	if string(raw) != `{"records":[],"stale":[],"edges":[]}` {
		t.Fatalf("got %s, want empty arrays", raw)
	}
}

func TestCheck_TwoCountriesSortedByCountryThenEntryID(t *testing.T) {
	f := makeFixture(t)
	laLink := f.link
	laLink.ID = "link-z"
	laLink.TargetKey = "la:vbpl:1"
	vnLink := f.link
	vnLink.ID = "link-a"
	vnLink.TargetKey = "vn:vbpl:1"

	_, err := Check(
		map[string][]knowledge.ControlLawLink{
			"vn": {vnLink},
			"la": {laLink},
		},
		f.controls,
		map[string]lawinput.Projection{
			"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{}},
			"la": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{}},
		},
	)
	if err == nil || !strings.HasPrefix(err.Error(), "link-z:") {
		t.Fatalf("expected country la entry link-z to sort before country vn entry link-a, got err=%v", err)
	}

	entries := []scopedLink{
		{country: "vn", link: knowledge.ControlLawLink{ID: "link-a", TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-1"}},
		{country: "la", link: knowledge.ControlLawLink{ID: "link-z", TargetKey: "la:vbpl:1", TargetAnchor: "dieu-1"}},
		{country: "vn", link: knowledge.ControlLawLink{ID: "link-b", TargetKey: "vn:vbpl:2", TargetAnchor: "dieu-2"}},
		{country: "la", link: knowledge.ControlLawLink{ID: "link-y", TargetKey: "la:vbpl:2", TargetAnchor: "dieu-2"}},
	}
	slices.SortFunc(entries, compareScopedLinks)
	got := make([]string, len(entries))
	for i, e := range entries {
		got[i] = e.country + "/" + e.link.ID
	}
	want := []string{"la/link-y", "la/link-z", "vn/link-a", "vn/link-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scoped link order = %v, want %v", got, want)
	}

	edges := []AdmittedEdge{
		{EntryID: "link-a", Control: f.link.Control, LawCountry: "vn", DocumentKey: "vn:vbpl:1", Anchor: "dieu-1", Relation: "related"},
		{EntryID: "link-z", Control: f.link.Control, LawCountry: "la", DocumentKey: "la:vbpl:1", Anchor: "dieu-1", Relation: "related"},
	}
	slices.SortFunc(edges, compareEdges)
	if edges[0].LawCountry != "la" || edges[1].LawCountry != "vn" {
		t.Fatalf("edge order = [%s %s], want [la vn]", edges[0].LawCountry, edges[1].LawCountry)
	}
}

package releasecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestStoredSmokeEdge_FromHandleEncodesCitation(t *testing.T) {
	edge := storedSmokeEdge{fromCode: "fw-alpha", fromVersion: "1", fromCitation: "A 1/2:3"}
	want := "fw:fw-alpha:1#" + businesskey.EncodeCitation("A 1/2:3")
	if got := edge.fromHandle(); got != want || got != "fw:fw-alpha:1#A%201%2F2%3A3" {
		t.Fatalf("fromHandle()=%q, want %q", got, want)
	}
}

func TestMappingEdgeMatches_TypedIdentities(t *testing.T) {
	within := storedSmokeEdge{
		kind:         "within_version",
		fromCode:     "fw-alpha",
		fromVersion:  "1",
		fromCitation: "A 1/2:3",
		fromResolved: true,
		toCode:       "fw-alpha",
		toVersion:    "1",
		toCitation:   "B 4/5:6",
		toResolved:   true,
		toInRelease:  true,
		relation:     "moved-to",
		source:       "nist-oscal",
		resolved:     true,
	}
	withinGot := serve.MappingEdge{
		Kind: "within_version",
		From: serve.MappingEnd{
			Handle:   "fw:fw-alpha:1#" + businesskey.EncodeCitation("A 1/2:3"),
			Version:  "fw:fw-alpha:1",
			Citation: "A 1/2:3",
			Title:    "Invented",
		},
		To: serve.MappingEnd{
			Handle:   "fw:fw-alpha:1#" + businesskey.EncodeCitation("B 4/5:6"),
			Version:  "fw:fw-alpha:1",
			Citation: "B 4/5:6",
			Title:    "Invented",
		},
		Relation: "moved-to",
		Source:   "nist-oscal",
		Resolved: true,
	}

	unresolvedCross := storedSmokeEdge{
		kind:         "cross_version",
		fromCode:     "fw-alpha",
		fromVersion:  "1",
		fromCitation: "A-1",
		fromResolved: true,
		toCode:       "fw-external",
		toVersion:    "9.99",
		toCitation:   "X-1",
		toResolved:   false,
		toInRelease:  false,
		relation:     "related",
		source:       "invented-external",
		resolved:     false,
	}
	unresolvedCrossGot := serve.MappingEdge{
		Kind:     "cross_version",
		From:     serve.MappingEnd{Handle: "fw:fw-alpha:1#A-1", Version: "fw:fw-alpha:1", Citation: "A-1", Title: "Invented"},
		To:       serve.MappingEnd{Code: "fw-external", Version: "9.99", Citation: "X-1"},
		Relation: "related",
		Source:   "invented-external",
		Resolved: false,
	}

	law := storedSmokeEdge{
		kind:           "control_law",
		fromCode:       "fw-alpha",
		fromVersion:    "1",
		fromCitation:   "A-1",
		fromResolved:   true,
		lawCountry:     "vn",
		lawDocumentKey: "vn:vbpl:1",
		lawAnchor:      "dieu-5",
		lawRelease:     "20990101",
		relation:       "related",
		source:         "reviewed-knowledge",
		resolved:       true,
	}
	lawGot := serve.MappingEdge{
		Kind:     "control_law",
		From:     serve.MappingEnd{Handle: "fw:fw-alpha:1#A-1", Version: "fw:fw-alpha:1", Citation: "A-1", Title: "Invented"},
		To:       serve.MappingEnd{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5", Release: "20990101"},
		Relation: "related",
		Source:   "reviewed-knowledge",
		Resolved: true,
	}

	cases := []struct {
		name string
		got  serve.MappingEdge
		want storedSmokeEdge
		ok   bool
	}{
		{"within_version exact encoded citations", withinGot, within, true},
		{"within_version wrong kind", func() serve.MappingEdge { e := withinGot; e.Kind = "cross_version"; return e }(), within, false},
		{"within_version wrong relation", func() serve.MappingEdge { e := withinGot; e.Relation = "related"; return e }(), within, false},
		{"within_version wrong source", func() serve.MappingEdge { e := withinGot; e.Source = "other"; return e }(), within, false},
		{"within_version wrong resolved", func() serve.MappingEdge { e := withinGot; e.Resolved = false; return e }(), within, false},
		{"within_version wrong source handle", func() serve.MappingEdge { e := withinGot; e.From.Handle = "fw:fw-alpha:1#A 1/2:3"; return e }(), within, false},
		{"within_version wrong source version", func() serve.MappingEdge { e := withinGot; e.From.Version = "fw:fw-alpha:2"; return e }(), within, false},
		{"within_version wrong source citation", func() serve.MappingEdge { e := withinGot; e.From.Citation = "A-9"; return e }(), within, false},
		{"within_version wrong target handle", func() serve.MappingEdge { e := withinGot; e.To.Handle = "fw:fw-alpha:1#B 4/5:6"; return e }(), within, false},
		{"within_version wrong target version", func() serve.MappingEdge { e := withinGot; e.To.Version = "fw:fw-beta:1"; return e }(), within, false},
		{"within_version wrong target citation", func() serve.MappingEdge { e := withinGot; e.To.Citation = "B-9"; return e }(), within, false},
		{"within_version non-empty code on resolved end", func() serve.MappingEdge { e := withinGot; e.To.Code = "fw-alpha"; return e }(), within, false},
		{"within_version leaked law country on control end", func() serve.MappingEdge { e := withinGot; e.To.Country = "vn"; return e }(), within, false},
		{"within_version leaked law key on control end", func() serve.MappingEdge { e := withinGot; e.To.Key = "vn:vbpl:1"; return e }(), within, false},
		{"within_version leaked law anchor on control end", func() serve.MappingEdge { e := withinGot; e.To.Anchor = "dieu-5"; return e }(), within, false},
		{"within_version leaked law release on control end", func() serve.MappingEdge { e := withinGot; e.To.Release = "20990101"; return e }(), within, false},
		{"cross_version unresolved exact", unresolvedCrossGot, unresolvedCross, true},
		{"cross_version unresolved wrong code", func() serve.MappingEdge { e := unresolvedCrossGot; e.To.Code = "fw-other"; return e }(), unresolvedCross, false},
		{"cross_version unresolved wrong version", func() serve.MappingEdge { e := unresolvedCrossGot; e.To.Version = "8.88"; return e }(), unresolvedCross, false},
		{"cross_version unresolved wrong citation", func() serve.MappingEdge { e := unresolvedCrossGot; e.To.Citation = "X-2"; return e }(), unresolvedCross, false},
		{"cross_version unresolved unexpected title", func() serve.MappingEdge { e := unresolvedCrossGot; e.To.Title = "Invented"; return e }(), unresolvedCross, false},
		{"cross_version unresolved unexpected handle", func() serve.MappingEdge { e := unresolvedCrossGot; e.To.Handle = "fw:fw-external:9.99#X-1"; return e }(), unresolvedCross, false},
		{"control_law exact", lawGot, law, true},
		{"control_law wrong country", func() serve.MappingEdge { e := lawGot; e.To.Country = "th"; return e }(), law, false},
		{"control_law wrong key", func() serve.MappingEdge { e := lawGot; e.To.Key = "vn:vbpl:2"; return e }(), law, false},
		{"control_law wrong anchor", func() serve.MappingEdge { e := lawGot; e.To.Anchor = "dieu-6"; return e }(), law, false},
		{"control_law wrong release", func() serve.MappingEdge { e := lawGot; e.To.Release = "20990102"; return e }(), law, false},
		{"control_law empty release", func() serve.MappingEdge { e := lawGot; e.To.Release = ""; return e }(), storedSmokeEdge{kind: "control_law", fromCode: "fw-alpha", fromVersion: "1", fromCitation: "A-1", fromResolved: true, lawCountry: "vn", lawDocumentKey: "vn:vbpl:1", lawAnchor: "dieu-5", relation: "related", source: "reviewed-knowledge", resolved: true}, false},
		{"control_law leaked control handle", func() serve.MappingEdge { e := lawGot; e.To.Handle = "fw:fw-alpha:1#A-1"; return e }(), law, false},
		{"control_law leaked control code", func() serve.MappingEdge { e := lawGot; e.To.Code = "fw-alpha"; return e }(), law, false},
		{"control_law leaked control version", func() serve.MappingEdge { e := lawGot; e.To.Version = "fw:fw-alpha:1"; return e }(), law, false},
		{"control_law leaked control citation", func() serve.MappingEdge { e := lawGot; e.To.Citation = "A-1"; return e }(), law, false},
		{"control_law leaked control title", func() serve.MappingEdge { e := lawGot; e.To.Title = "Invented"; return e }(), law, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mappingEdgeMatches(tc.got, tc.want); got != tc.ok {
				t.Fatalf("mappingEdgeMatches=%t, want %t", got, tc.ok)
			}
		})
	}
}

type fakeMappingQuerier struct {
	pages    []serve.MappingsResponse
	requests []serve.MappingsRequest
}

func (f *fakeMappingQuerier) Release() string { return "20990101" }

func (f *fakeMappingQuerier) Mappings(_ context.Context, req serve.MappingsRequest, _ serve.Caller) (serve.MappingsResponse, error) {
	idx := len(f.requests)
	if idx >= len(f.pages) {
		idx = len(f.pages) - 1
	}
	f.requests = append(f.requests, req)
	return f.pages[idx], nil
}

func assertPagedRequests(t *testing.T, got []serve.MappingsRequest, wantLimit int, wantCursors []string) {
	t.Helper()
	var cursors []string
	for i, req := range got {
		if req.Limit != wantLimit {
			t.Fatalf("request %d limit=%d, want %d", i, req.Limit, wantLimit)
		}
		cursors = append(cursors, req.Cursor)
	}
	if !slices.Equal(cursors, wantCursors) {
		t.Fatalf("cursors=%q, want %q", cursors, wantCursors)
	}
}

func TestMappingPaging_MultiPageAndRepeatedCursorGuard(t *testing.T) {
	want := storedSmokeEdge{
		kind:         "within_version",
		fromCode:     "fw-alpha",
		fromVersion:  "1",
		fromCitation: "A-1",
		fromResolved: true,
		toCode:       "fw-alpha",
		toVersion:    "1",
		toCitation:   "A-3",
		toResolved:   true,
		relation:     "related",
		source:       "nist-oscal",
		resolved:     true,
	}
	sameKindOtherTarget := serve.MappingEdge{
		Kind:     "within_version",
		From:     serve.MappingEnd{Handle: "fw:fw-alpha:1#A-1", Version: "fw:fw-alpha:1", Citation: "A-1"},
		To:       serve.MappingEnd{Handle: "fw:fw-alpha:1#A-2", Version: "fw:fw-alpha:1", Citation: "A-2"},
		Relation: "related",
		Source:   "nist-oscal",
		Resolved: true,
	}
	otherKind := serve.MappingEdge{
		Kind:     "cross_version",
		From:     serve.MappingEnd{Handle: "fw:fw-alpha:1#A-1", Version: "fw:fw-alpha:1", Citation: "A-1"},
		To:       serve.MappingEnd{Handle: "fw:fw-beta:1#A-1", Version: "fw:fw-beta:1", Citation: "A-1"},
		Relation: "related",
		Source:   "invented",
		Resolved: true,
	}
	lawEdge := serve.MappingEdge{
		Kind:     "control_law",
		From:     serve.MappingEnd{Handle: "fw:fw-alpha:1#A-1", Version: "fw:fw-alpha:1", Citation: "A-1"},
		To:       serve.MappingEnd{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5", Release: "20990101"},
		Relation: "related",
		Source:   "reviewed-knowledge",
		Resolved: true,
	}
	match := serve.MappingEdge{
		Kind:     "within_version",
		From:     serve.MappingEnd{Handle: "fw:fw-alpha:1#A-1", Version: "fw:fw-alpha:1", Citation: "A-1"},
		To:       serve.MappingEnd{Handle: "fw:fw-alpha:1#A-3", Version: "fw:fw-alpha:1", Citation: "A-3"},
		Relation: "related",
		Source:   "nist-oscal",
		Resolved: true,
	}
	req := serve.MappingsRequest{Release: "20990101", Handle: "fw:fw-alpha:1#A-1"}

	t.Run("present_refuses_same_kind_target_mismatch", func(t *testing.T) {
		fake := &fakeMappingQuerier{pages: []serve.MappingsResponse{{Edges: []serve.MappingEdge{sameKindOtherTarget}}}}
		err := requireEdgePresent(t.Context(), fake, req, serve.Caller{}, want, 1, "mappings handle", "mappings handle result")
		if err == nil || err.Error() != "frameworks release-check mappings handle result: Go type serve.failure" {
			t.Fatalf("target mismatch err=%v", err)
		}
		assertPagedRequests(t, fake.requests, 1, []string{""})
	})

	t.Run("present_multi_page_passes", func(t *testing.T) {
		fake := &fakeMappingQuerier{pages: []serve.MappingsResponse{
			{Edges: []serve.MappingEdge{sameKindOtherTarget}, NextCursor: "p2"},
			{Edges: []serve.MappingEdge{otherKind}, NextCursor: "p3"},
			{Edges: []serve.MappingEdge{match}},
		}}
		if err := requireEdgePresent(t.Context(), fake, req, serve.Caller{}, want, 1, "mappings handle", "mappings handle result"); err != nil {
			t.Fatalf("multi-page lookup failed: %v", err)
		}
		assertPagedRequests(t, fake.requests, 1, []string{"", "p2", "p3"})
	})

	t.Run("absent_multi_page_passes", func(t *testing.T) {
		fake := &fakeMappingQuerier{pages: []serve.MappingsResponse{
			{Edges: []serve.MappingEdge{otherKind}, NextCursor: "p2"},
			{Edges: []serve.MappingEdge{sameKindOtherTarget}, NextCursor: "p3"},
			{Edges: []serve.MappingEdge{otherKind}},
		}}
		if err := requireKindAbsent(t.Context(), fake, req, serve.Caller{}, "control_law", 1, "mappings handle", "mappings absent handle"); err != nil {
			t.Fatalf("absent multi-page lookup failed: %v", err)
		}
		assertPagedRequests(t, fake.requests, 1, []string{"", "p2", "p3"})
	})

	t.Run("absent_refuses_kind_on_page_two", func(t *testing.T) {
		fake := &fakeMappingQuerier{pages: []serve.MappingsResponse{
			{Edges: []serve.MappingEdge{otherKind}, NextCursor: "p2"},
			{Edges: []serve.MappingEdge{lawEdge}, NextCursor: "p3"},
		}}
		err := requireKindAbsent(t.Context(), fake, req, serve.Caller{}, "control_law", 1, "mappings handle", "mappings absent handle")
		if err == nil || err.Error() != "frameworks release-check mappings absent handle: Go type serve.failure" {
			t.Fatalf("absent page-2 err=%v", err)
		}
		assertPagedRequests(t, fake.requests, 1, []string{"", "p2"})
	})

	for _, step := range []string{"mappings handle", "mappings pair"} {
		t.Run("repeated_cursor_"+step, func(t *testing.T) {
			loopPresent := &fakeMappingQuerier{pages: []serve.MappingsResponse{
				{Edges: []serve.MappingEdge{otherKind}, NextCursor: "loop"},
				{Edges: []serve.MappingEdge{otherKind}, NextCursor: "loop"},
			}}
			err := requireEdgePresent(t.Context(), loopPresent, req, serve.Caller{}, want, 1, step, step+" result")
			if err == nil || err.Error() != "frameworks release-check "+step+": Go type serve.failure" {
				t.Fatalf("present repeated cursor err=%v", err)
			}
			assertPagedRequests(t, loopPresent.requests, 1, []string{"", "loop"})

			loopAbsent := &fakeMappingQuerier{pages: []serve.MappingsResponse{
				{Edges: []serve.MappingEdge{otherKind}, NextCursor: "loop"},
				{Edges: []serve.MappingEdge{otherKind}, NextCursor: "loop"},
			}}
			err = requireKindAbsent(t.Context(), loopAbsent, req, serve.Caller{}, "control_law", 1, step, "mappings absent handle")
			if err == nil || err.Error() != "frameworks release-check "+step+": Go type serve.failure" {
				t.Fatalf("absent repeated cursor err=%v", err)
			}
			assertPagedRequests(t, loopAbsent.requests, 1, []string{"", "loop"})
		})
	}
}

func TestFrameworksSmoke_ClosedCountOnlyJSON(t *testing.T) {
	report := FrameworksSmoke{
		Status:              "ok",
		SearchHits:          1,
		ReadItems:           1,
		MappingHandleChecks: 3,
		MappingPairChecks:   2,
		EdgeKindsPresent:    3,
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":2,"edge_kinds_present":3}`
	if string(raw) != want {
		t.Fatalf("unexpected smoke JSON: %s", raw)
	}
}

func TestFrameworksCheckFailure_EdgeSteps(t *testing.T) {
	marker := "invented protected citation A-1 and quote"
	for _, step := range []string{
		"edge source version",
		"evidence dependencies",
		"control law evidence",
		"mapping targets",
		"mappings handle",
		"mappings handle result",
		"mappings pair",
		"mappings pair result",
		"mappings absent handle",
		"mappings absent pair",
	} {
		t.Run(step, func(t *testing.T) {
			goErr := frameworksCheckFailure(step, fmt.Errorf("%s: %w", marker, serve.ErrUnavailable))
			if goErr.Error() != "frameworks release-check "+step+": Go type serve.failure" {
				t.Fatalf("unexpected Go failure: %s", goErr)
			}
			sqlErr := frameworksCheckFailure(step, &pgconn.PgError{Code: "42P01", Message: marker, Detail: marker})
			if sqlErr.Error() != "frameworks release-check "+step+": SQLSTATE 42P01" {
				t.Fatalf("unexpected SQL failure: %s", sqlErr)
			}
			for _, got := range []error{goErr, sqlErr} {
				if strings.Contains(fmt.Sprintf("%+v %#v", got, got), marker) || errors.Unwrap(got) != nil {
					t.Fatal("leaked protected error detail")
				}
			}
		})
	}
}

package linkcheck

import (
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
)

func TestCompleteDraft_ValidMatchesCheck(t *testing.T) {
	f := makeFixture(t)
	draft := knowledge.ControlLawLink{
		ID:           f.link.ID,
		Control:      f.link.Control,
		TargetKey:    f.link.TargetKey,
		TargetAnchor: f.link.TargetAnchor,
		RelationKind: f.link.RelationKind,
		Quote:        f.link.Quote,
		Reviewed:     knowledge.Reviewed{Date: "2099-11-18", By: "owner", Method: "human"},
	}

	completed := CompleteDraft(draft, f.controls, f.target)
	if completed.Contract != knowledge.ContractVersion {
		t.Fatalf("Contract = %d, want %d", completed.Contract, knowledge.ContractVersion)
	}
	if !reflect.DeepEqual(completed.TargetDepends, f.link.TargetDepends) {
		t.Fatalf("TargetDepends = %+v, want %+v", completed.TargetDepends, f.link.TargetDepends)
	}
	if completed.TargetOwnSHA256 != f.link.TargetOwnSHA256 {
		t.Fatalf("TargetOwnSHA256 = %q, want %q", completed.TargetOwnSHA256, f.link.TargetOwnSHA256)
	}
	if completed.ControlSHA256 != f.link.ControlSHA256 {
		t.Fatalf("ControlSHA256 = %q, want %q", completed.ControlSHA256, f.link.ControlSHA256)
	}

	res, err := Check(
		map[string][]knowledge.ControlLawLink{"vn": {completed}},
		f.controls,
		map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}}},
	)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(res.Stale) != 0 || len(res.Edges) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestCompleteDraft_StaleAndInvalidFlowThroughCheck(t *testing.T) {
	t.Run("absent control produces stale 1", func(t *testing.T) {
		f := makeFixture(t)
		draft := f.link
		draft.Control.Citation = "A.99"
		draft.Contract = 0
		draft.TargetDepends = knowledge.ProvisionDepends{}
		draft.TargetOwnSHA256 = ""
		draft.ControlSHA256 = ""

		completed := CompleteDraft(draft, f.controls, f.target)
		res, err := Check(
			map[string][]knowledge.ControlLawLink{"vn": {completed}},
			f.controls,
			map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}}},
		)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if len(res.Stale) != 1 || res.Stale[0].Reason != StaleControlAbsent {
			t.Fatalf("stale = %+v, want reason 1", res.Stale)
		}
	})

	t.Run("absent control with non-plain ancestor anchor still produces stale 1", func(t *testing.T) {
		f := makeFixture(t)
		draft := f.link
		draft.Control.Citation = "A.99"
		draft.Contract = 0
		draft.TargetDepends = knowledge.ProvisionDepends{}
		draft.TargetOwnSHA256 = ""
		draft.ControlSHA256 = ""
		target := f.target
		target.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "sec_1", Heading: "Secret chapter", Ambiguous: false}}
		target.AnchorAmbiguous = false

		completed := CompleteDraft(draft, f.controls, target)
		res, err := Check(
			map[string][]knowledge.ControlLawLink{"vn": {completed}},
			f.controls,
			map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{target}}},
		)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if len(res.Stale) != 1 || res.Stale[0].Reason != StaleControlAbsent {
			t.Fatalf("stale = %+v, want reason 1", res.Stale)
		}
	})

	t.Run("absent document produces stale 2", func(t *testing.T) {
		f := makeFixture(t)
		draft := f.link
		draft.Contract = 0
		draft.TargetDepends = knowledge.ProvisionDepends{}
		draft.TargetOwnSHA256 = ""
		draft.ControlSHA256 = ""
		target := f.target
		target.Document = lawinput.ProjectedDocument{Present: false}
		target.Present = false
		target.Text = ""
		target.Heading = ""
		target.Ancestors = []lawinput.ProjectedAncestor{}
		target.OwnText = ""

		completed := CompleteDraft(draft, f.controls, target)
		res, err := Check(
			map[string][]knowledge.ControlLawLink{"vn": {completed}},
			f.controls,
			map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{target}}},
		)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if len(res.Stale) != 1 || res.Stale[0].Reason != StaleLawUnavailable {
			t.Fatalf("stale = %+v, want reason 2", res.Stale)
		}
	})

	t.Run("ambiguous suffixed ancestor produces stale 3", func(t *testing.T) {
		f := makeFixture(t)
		draft := f.link
		draft.Contract = 0
		draft.TargetDepends = knowledge.ProvisionDepends{}
		draft.TargetOwnSHA256 = ""
		draft.ControlSHA256 = ""
		target := f.target
		target.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "chuong-1~2", Heading: "Secret chapter", Ambiguous: true}}
		target.AnchorAmbiguous = true

		completed := CompleteDraft(draft, f.controls, target)
		res, err := Check(
			map[string][]knowledge.ControlLawLink{"vn": {completed}},
			f.controls,
			map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{target}}},
		)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if len(res.Stale) != 1 || res.Stale[0].Reason != StaleLawAmbiguous {
			t.Fatalf("stale = %+v, want reason 3", res.Stale)
		}
	})

	t.Run("quote only in child fails quote check without leaking", func(t *testing.T) {
		f := makeFixture(t)
		draft := f.link
		draft.Quote = "Clause two duty."
		draft.Contract = 0
		draft.TargetDepends = knowledge.ProvisionDepends{}
		draft.TargetOwnSHA256 = ""
		draft.ControlSHA256 = ""

		completed := CompleteDraft(draft, f.controls, f.target)
		_, err := Check(
			map[string][]knowledge.ControlLawLink{"vn": {completed}},
			f.controls,
			map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{f.target}}},
		)
		if err == nil || !strings.Contains(err.Error(), "quote is not in target own text") {
			t.Fatalf("err = %v, want quote error", err)
		}
		if strings.Contains(err.Error(), draft.Quote) {
			t.Fatalf("error leaked quote: %v", err)
		}
	})
}

package lawreview

import (
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/knowledge"
)

func TestBuildTargetDepends_AvailabilityAmbiguityAndHashes(t *testing.T) {
	base := TargetFacts{
		DocumentPresent: true,
		TextComplete:    true,
		BaselineServed:  false,
		NumberNorm:      "09/2020/TT-NHNN",
		TextSource:      "source_tree",
		TargetPresent:   true,
		Text:            "Full article text.\nClause text.",
		Heading:         "Article Heading",
		Ancestors:       []ResolvedAnchor{{Anchor: "chuong-1", Heading: "Chapter Heading"}},
		OwnText:         "Full article text.",
	}

	if !TargetAvailable("vn:vbpl:1", "dieu-5", base) {
		t.Fatal("expected base target to be available")
	}
	dep, ownSHA, reason := BuildTargetDepends("vn:vbpl:1", "dieu-5", base)
	if reason != "" {
		t.Fatalf("reason = %q, want empty", reason)
	}
	wantDep := knowledge.ProvisionDepends{
		NumberNorm:    "09/2020/TT-NHNN",
		TextSource:    "source_tree",
		TextSHA256:    knowledge.Hash(base.Text),
		HeadingSHA256: knowledge.Hash(base.Heading),
		Ancestors:     []knowledge.Ancestor{{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash("Chapter Heading")}},
	}
	if !reflect.DeepEqual(dep, wantDep) {
		t.Fatalf("dep = %+v, want %+v", dep, wantDep)
	}
	if ownSHA != knowledge.Hash(base.OwnText) {
		t.Fatalf("ownSHA = %q, want %q", ownSHA, knowledge.Hash(base.OwnText))
	}
	link := knowledge.ControlLawLink{
		TargetKey:       "vn:vbpl:1",
		TargetAnchor:    "dieu-5",
		Contract:        knowledge.ContractVersion,
		TargetDepends:   dep,
		TargetOwnSHA256: ownSHA,
	}
	if got := CheckTargetDepends(link, base); got != "" {
		t.Fatalf("CheckTargetDepends = %q, want empty", got)
	}

	cases := []struct {
		name       string
		anchor     string
		edit       func(*TargetFacts)
		wantAvail  bool
		wantReason string
	}{
		{"absent document", "dieu-5", func(f *TargetFacts) { f.DocumentPresent = false }, false, "2"},
		{"incomplete document", "dieu-5", func(f *TargetFacts) { f.TextComplete = false }, false, "2"},
		{"baseline served", "dieu-5", func(f *TargetFacts) { f.BaselineServed = true }, false, "2"},
		{"absent target", "dieu-5", func(f *TargetFacts) { f.TargetPresent = false }, false, "2"},
		{"unreadable handle", "dieu-" + strings.Repeat("1", 510), nil, false, "2"},
		{"ambiguous target", "dieu-5", func(f *TargetFacts) { f.AnchorAmbiguous = true }, true, "3"},
		{"ambiguous ancestor", "dieu-5", func(f *TargetFacts) {
			f.Ancestors = []ResolvedAnchor{{Anchor: "chuong-1~2", Heading: "Ch", Ambiguous: true}}
		}, true, "3"},
		{"ambiguous own text", "dieu-5", func(f *TargetFacts) { f.OwnTextAmbiguous = true }, true, "3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := base
			if tc.edit != nil {
				tc.edit(&f)
			}
			if got := TargetAvailable("vn:vbpl:1", tc.anchor, f); got != tc.wantAvail {
				t.Fatalf("TargetAvailable = %v, want %v", got, tc.wantAvail)
			}
			_, _, gotReason := BuildTargetDepends("vn:vbpl:1", tc.anchor, f)
			if gotReason != tc.wantReason {
				t.Fatalf("BuildTargetDepends reason = %q, want %q", gotReason, tc.wantReason)
			}
		})
	}
}

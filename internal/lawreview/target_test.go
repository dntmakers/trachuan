package lawreview

import (
	"testing"

	"danny.vn/trachuan/internal/knowledge"
)

func TestEvaluateTarget_MatchesLawRules(t *testing.T) {
	baseText := "Article intro.\nClause two duty."
	baseOwn := "Article intro."
	baseLink := knowledge.ControlLawLink{
		ID:           "law-one",
		TargetKey:    "vn:vbpl:1",
		TargetAnchor: "dieu-5",
		RelationKind: "related",
		Quote:        "Article intro.",
		Contract:     knowledge.ContractVersion,
		TargetDepends: knowledge.ProvisionDepends{
			NumberNorm:    "1",
			TextSource:    "source_tree",
			TextSHA256:    knowledge.Hash(baseText),
			HeadingSHA256: knowledge.Hash("Heading"),
			Ancestors:     []knowledge.Ancestor{{Anchor: "chuong-1", HeadingSHA256: knowledge.Hash("Chapter")}},
		},
		TargetOwnSHA256: knowledge.Hash(baseOwn),
	}
	baseFacts := TargetFacts{
		DocumentPresent: true,
		TextComplete:    true,
		NumberNorm:      "1",
		TextSource:      "source_tree",
		TargetPresent:   true,
		Text:            baseText,
		Heading:         "Heading",
		Ancestors:       []ResolvedAnchor{{Anchor: "chuong-1", Heading: "Chapter"}},
		OwnText:         baseOwn,
	}

	tests := []struct {
		name        string
		editLink    func(*knowledge.ControlLawLink)
		editFacts   func(*TargetFacts)
		wantOutcome string
		wantReason  string
		wantErr     bool
	}{
		{
			name:        "applied",
			wantOutcome: knowledge.OutcomeApplied,
		},
		{
			name:        "document absent",
			editFacts:   func(f *TargetFacts) { f.DocumentPresent = false },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name:        "incomplete",
			editFacts:   func(f *TargetFacts) { f.TextComplete = false },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name:        "baseline",
			editFacts:   func(f *TargetFacts) { f.BaselineServed = true },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name:        "target absent",
			editFacts:   func(f *TargetFacts) { f.TargetPresent = false },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "2",
		},
		{
			name:        "target anchor ambiguous",
			editFacts:   func(f *TargetFacts) { f.AnchorAmbiguous = true },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "3",
		},
		{
			name:        "ancestor anchor ambiguous",
			editFacts:   func(f *TargetFacts) { f.Ancestors[0].Ambiguous = true },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "3",
		},
		{
			name:        "own text ambiguous",
			editFacts:   func(f *TargetFacts) { f.OwnTextAmbiguous = true },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "3",
		},
		{
			name:        "contract mismatch",
			editLink:    func(l *knowledge.ControlLawLink) { l.Contract = 2 },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name:        "own sha mismatch",
			editFacts:   func(f *TargetFacts) { f.OwnText = "Article intro changed." },
			wantOutcome: knowledge.OutcomeStale,
			wantReason:  "4",
		},
		{
			name:     "quote mismatch is error when dependencies match",
			editLink: func(l *knowledge.ControlLawLink) { l.Quote = "Clause two duty." },
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			link := baseLink
			link.TargetDepends.Ancestors = append([]knowledge.Ancestor(nil), baseLink.TargetDepends.Ancestors...)
			facts := baseFacts
			facts.Ancestors = append([]ResolvedAnchor(nil), baseFacts.Ancestors...)
			if tc.editLink != nil {
				tc.editLink(&link)
			}
			if tc.editFacts != nil {
				tc.editFacts(&facts)
			}
			got, err := EvaluateTarget(link, facts)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got record %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Outcome != tc.wantOutcome || got.Reason != tc.wantReason {
				t.Fatalf("got (%s, %s), want (%s, %s)", got.Outcome, got.Reason, tc.wantOutcome, tc.wantReason)
			}
		})
	}
}

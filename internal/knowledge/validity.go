package knowledge

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type ValiditySource struct {
	Key, Anchor, Quote, SourceURL string
	Fields                        []string
	Dates                         map[string]string
	DocumentID, ProvisionID       int64
}

type ValidityRow struct {
	Position                            int
	Claim                               ValidityClaim
	TargetDocumentID, TargetProvisionID int64
	Sources                             []ValiditySource
}

func (c *checker) checkProvisionValidity(ctx context.Context, claim ValidityClaim) (Record, *ValidityRow, string, error) {
	sides := []*side{{key: claim.TargetKey, anchor: claim.TargetAnchor, numberNorm: claim.TargetDepends.NumberNorm, want: claim.TargetDepends, named: true}}
	for _, evidence := range claim.Evidence {
		sides = append(sides, &side{key: evidence.Key, anchor: evidence.Anchor, numberNorm: evidence.Depends.NumberNorm, want: evidence.Depends, named: true})
	}
	record := Record{ID: claim.ID, Kind: KindValidity, TargetKey: claim.TargetKey}
	reason, err := c.resolveValidity(ctx, sides)
	if err != nil {
		return Record{}, nil, "", err
	}
	if reason != "" {
		record.Outcome, record.Reason = OutcomeStale, reason
		return record, nil, "", nil
	}
	if claim.Contract != 1 && claim.Contract != 2 {
		record.Outcome, record.Reason = OutcomeStale, ReasonContract
		return record, nil, "", nil
	}
	for _, source := range sides {
		if source.want.NumberNorm != source.doc.NumberNorm {
			record.Outcome, record.Reason = OutcomeStale, ReasonNumberNorm
			return record, nil, "", nil
		}
		if source.want.TextSource != source.doc.TextSource {
			record.Outcome, record.Reason = OutcomeStale, ReasonTextSource
			return record, nil, "", nil
		}
		var text string
		text, err = c.reader.ProvisionText(ctx, source.node.ID)
		if err != nil {
			return Record{}, nil, "", fmt.Errorf("read knowledge provision text: %w", err)
		}
		source.text = text
		if source.want.TextSHA256 != Hash(text) {
			record.Outcome, record.Reason = OutcomeStale, ReasonText
			return record, nil, "", nil
		}
		if source.want.HeadingSHA256 != Hash(source.node.Heading) {
			record.Outcome, record.Reason = OutcomeStale, ReasonHeading
			return record, nil, "", nil
		}
		if !slices.Equal(source.want.Ancestors, source.tree.ancestors(source.node)) {
			record.Outcome, record.Reason = OutcomeStale, ReasonAncestors
			return record, nil, "", nil
		}
	}
	for _, source := range sides[1:] {
		if source.doc.SourceURL == "" {
			record.Outcome, record.Reason = OutcomeStale, ReasonSourceURL
			return record, nil, "", nil
		}
	}
	for index, evidence := range claim.Evidence {
		if problem := verifyValidityEvidence(sides[index+1].text, evidence, claim); problem != "" {
			return Record{}, nil, fmt.Sprintf("evidence[%d]: %s", index, problem), nil
		}
	}
	row := &ValidityRow{Position: claim.Position, Claim: claim, TargetDocumentID: sides[0].doc.ID, TargetProvisionID: sides[0].node.ID, Sources: make([]ValiditySource, 0, len(claim.Evidence))}
	for index, evidence := range claim.Evidence {
		source := sides[index+1]
		row.Sources = append(row.Sources, ValiditySource{Key: evidence.Key, Anchor: evidence.Anchor, Quote: evidence.Quote, SourceURL: source.doc.SourceURL, Fields: slices.Clone(evidence.Fields), Dates: cloneDateMap(evidence.Dates), DocumentID: source.doc.ID, ProvisionID: source.node.ID})
	}
	record.Outcome = OutcomeApplied
	return record, row, "", nil
}

func (c *checker) resolveValidity(ctx context.Context, sides []*side) (string, error) {
	for _, source := range sides {
		document, ok := c.documents[source.key]
		if !ok {
			return ReasonDocumentAbsent, nil
		}
		source.doc = document
		if c.baseline[source.key] {
			return ReasonBaseline, nil
		}
		if !source.doc.TextComplete {
			return ReasonIncomplete, nil
		}
		provisions, err := c.tree(ctx, source.doc.ID)
		if err != nil {
			return "", err
		}
		source.tree = provisions
		source.node = provisions.byAnchor[source.anchor]
		if source.node == nil {
			return ReasonAnchorAbsent, nil
		}
		if provisions.ambiguous(source.node) {
			return ReasonAmbiguous, nil
		}
	}
	return "", nil
}

func verifyValidityEvidence(text string, evidence ValidityEvidence, claim ValidityClaim) string {
	if !strings.Contains(text, evidence.Quote) {
		return "quote is not in the source provision's own text"
	}
	if len(evidence.Dates) == 0 {
		return ""
	}
	tokens := make([]dateToken, 0, len(evidence.Dates))
	for _, field := range []string{"eff_from", "eff_to"} {
		token, ok := evidence.Dates[field]
		if !ok {
			continue
		}
		var date *string
		if field == "eff_from" {
			date = claim.EffFrom
		} else {
			date = claim.EffTo
		}
		if date == nil || !slices.Contains(evidence.Fields, field) {
			return "date evidence does not match assigned claim fields"
		}
		tokens = append(tokens, dateToken{token: token, date: *date})
	}
	if len(tokens) != len(evidence.Dates) || !literalDateProof(text, evidence.Quote, tokens) {
		return "quoted date does not prove the claim date"
	}
	return ""
}

func cloneDateMap(source map[string]string) map[string]string {
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

type observedValue[T any] struct {
	Available bool `json:"available"`
	Value     T    `json:"value"`
}

type observedDocument struct {
	Key          string                `json:"key"`
	Present      bool                  `json:"present"`
	ID           observedValue[int64]  `json:"id"`
	Number       observedValue[string] `json:"number"`
	NumberNorm   observedValue[string] `json:"number_norm"`
	TextSource   observedValue[string] `json:"text_source"`
	TextComplete observedValue[bool]   `json:"text_complete"`
	Baseline     observedValue[bool]   `json:"baseline"`
	Provisions   []observedProvision   `json:"provisions"`
}

type observedProvision struct {
	Anchor        string                    `json:"anchor"`
	Present       bool                      `json:"present"`
	Ambiguous     observedValue[bool]       `json:"ambiguous"`
	TextSHA256    observedValue[string]     `json:"text_sha256"`
	HeadingSHA256 observedValue[string]     `json:"heading_sha256"`
	Ancestors     observedValue[[]Ancestor] `json:"ancestors"`
}

type dependencyObservation struct {
	Contract          int                `json:"contract"`
	ValidatorContract int                `json:"validator_contract"`
	Documents         []observedDocument `json:"documents"`
}

func observeClaim(ctx context.Context, checks *checker, claim Claim) (string, error) {
	keys := []string{claim.ActingKey, claim.TargetKey}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	anchors := map[string][]string{claim.ActingKey: {claim.ActingAnchor}}
	if claim.Kind == KindEffect {
		anchors[claim.TargetKey] = append(anchors[claim.TargetKey], claim.TargetAnchor)
	}
	observation := dependencyObservation{Contract: claim.Contract, ValidatorContract: ContractVersion, Documents: make([]observedDocument, 0, len(keys))}
	for _, key := range keys {
		item := observedDocument{Key: key, Baseline: observedValue[bool]{Available: true, Value: checks.baseline[key]}, Provisions: []observedProvision{}}
		document, exists := checks.documents[key]
		if exists {
			item.Present = true
			item.ID = observedValue[int64]{Available: true, Value: document.ID}
			item.Number = observedValue[string]{Available: true, Value: document.Number}
			item.NumberNorm = observedValue[string]{Available: true, Value: document.NumberNorm}
			item.TextSource = observedValue[string]{Available: true, Value: document.TextSource}
			item.TextComplete = observedValue[bool]{Available: true, Value: document.TextComplete}
			requested := anchors[key]
			if len(requested) > 0 {
				t, readErr := checks.tree(ctx, document.ID)
				if readErr != nil {
					return "", fmt.Errorf("read observation provisions for %s: %w", key, readErr)
				}
				slices.Sort(requested)
				for _, anchor := range slices.Compact(requested) {
					provision, observeErr := observeProvision(ctx, checks.reader, t, anchor)
					if observeErr != nil {
						return "", fmt.Errorf("observe provision %s %s: %w", key, anchor, observeErr)
					}
					item.Provisions = append(item.Provisions, provision)
				}
			}
		}
		observation.Documents = append(observation.Documents, item)
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return "", fmt.Errorf("encode dependency observation: %w", err)
	}
	return Hash(string(encoded)), nil
}

func observeProvision(ctx context.Context, reader Reader, t *tree, anchor string) (observedProvision, error) {
	item := observedProvision{Anchor: anchor}
	node := t.byAnchor[anchor]
	if node == nil {
		return item, nil
	}
	item.Present = true
	item.Ambiguous = observedValue[bool]{Available: true, Value: t.ambiguous(node)}
	item.HeadingSHA256 = observedValue[string]{Available: true, Value: Hash(node.Heading)}
	text, err := reader.ProvisionText(ctx, node.ID)
	if err != nil {
		return observedProvision{}, err
	}
	item.TextSHA256 = observedValue[string]{Available: true, Value: Hash(text)}
	lineage := t.lineage(node)
	ancestors := make([]Ancestor, 0, len(lineage)-1)
	complete := true
	for _, provision := range lineage[:len(lineage)-1] {
		ancestors = append(ancestors, Ancestor{Anchor: provision.Anchor, HeadingSHA256: Hash(provision.Heading)})
		if provision.ParentID != nil && t.byID[*provision.ParentID] == nil {
			complete = false
		}
	}
	if node.ParentID != nil && t.byID[*node.ParentID] == nil {
		complete = false
	}
	item.Ancestors = observedValue[[]Ancestor]{Available: complete, Value: ancestors}
	return item, nil
}

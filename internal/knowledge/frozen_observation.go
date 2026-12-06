package knowledge

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type FrozenObservation struct {
	Entry []any `json:"entry"`
	State []any `json:"state"`
}

func frozenDependency(d ProvisionDepends) []any {
	ancestors := make([]any, 0, len(d.Ancestors))
	for _, a := range d.Ancestors {
		ancestors = append(ancestors, []any{a.Anchor, a.HeadingSHA256})
	}
	return []any{d.NumberNorm, d.TextSource, d.TextSHA256, d.HeadingSHA256, ancestors}
}

func CanonicalClaim(c Claim) ([]any, error) {
	var anchor, target any
	switch c.Kind {
	case KindEffect:
		anchor, target = c.TargetAnchor, frozenDependency(c.TargetDepends)
	case KindRelation:
		target = []any{c.TargetNumberNorm}
	default:
		return nil, fmt.Errorf("unsupported claim kind %q", c.Kind)
	}
	review := []any{c.Reviewed.Date, c.Reviewed.By, c.Reviewed.Method, nil, nil, nil}
	if c.Reviewed.Method == "model-adjudicated" {
		review[3], review[4], review[5] = c.Reviewed.Batch, c.Reviewed.SampleRead, c.Reviewed.SampleOf
	}
	return []any{c.ID, c.Kind, c.TargetKey, anchor, c.ActingKey, c.ActingAnchor, c.RelationKind, c.Quote, c.Contract, frozenDependency(c.ActingDepends), target, review}, nil
}

type frozenReference struct {
	key, anchor string
	depends     ProvisionDepends
}

func collectFrozenObservation(ctx context.Context, c *checker, claim Claim) (*FrozenObservation, error) {
	if c.duplicateDocuments {
		return nil, fmt.Errorf("duplicate document identity")
	}
	entry, err := CanonicalClaim(claim)
	if err != nil {
		return nil, err
	}
	keys := []string{claim.ActingKey, claim.TargetKey}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	documents := make([]any, 0, len(keys))
	for _, key := range keys {
		d, ok := c.documents[key]
		if ok {
			documents = append(documents, []any{key, "present", d.NumberNorm, d.TextSource, d.TextComplete, c.baseline[key]})
		} else {
			documents = append(documents, []any{key, "absent", nil, nil, nil, c.baseline[key]})
		}
	}
	refs := []frozenReference{{claim.ActingKey, claim.ActingAnchor, claim.ActingDepends}}
	if claim.Kind == KindEffect {
		refs = append(refs, frozenReference{claim.TargetKey, claim.TargetAnchor, claim.TargetDepends})
	}
	slices.SortFunc(refs, func(a, b frozenReference) int {
		if n := strings.Compare(a.key, b.key); n != 0 {
			return n
		}
		return strings.Compare(a.anchor, b.anchor)
	})
	provisions := make([]any, 0, len(refs))
	for _, ref := range refs {
		p, err := frozenProvision(ctx, c, ref)
		if err != nil {
			return nil, err
		}
		provisions = append(provisions, p)
	}
	return &FrozenObservation{Entry: entry, State: []any{"knowledge-stale-observation/1", ContractVersion, documents, provisions}}, nil
}

func frozenProvision(ctx context.Context, c *checker, ref frozenReference) ([]any, error) {
	var t *tree
	presence := "document_absent"
	if doc, ok := c.documents[ref.key]; ok {
		var err error
		t, err = c.tree(ctx, doc.ID)
		if err != nil {
			return nil, err
		}
		if err = validateFrozenTree(t); err != nil {
			return nil, err
		}
		presence = "anchor_absent"
	}
	refs := make([]any, 0, len(ref.depends.Ancestors))
	for _, a := range ref.depends.Ancestors {
		refs = append(refs, frozenAncestor(t, a.Anchor, presence))
	}
	result := []any{ref.key, ref.anchor, presence, nil, nil, nil, nil, refs}
	if t == nil || t.byAnchor[ref.anchor] == nil {
		return result, nil
	}
	node := t.byAnchor[ref.anchor]
	text, err := c.reader.ProvisionText(ctx, node.ID)
	if err != nil {
		return nil, fmt.Errorf("read provision text: %w", err)
	}
	lineage := t.lineage(node)
	actual := make([]any, 0, len(lineage)-1)
	for _, a := range lineage[:len(lineage)-1] {
		actual = append(actual, frozenAncestor(t, a.Anchor, presence))
	}
	result[2], result[3], result[4], result[5], result[6] = "present", Hash(text), Hash(node.Heading), t.ambiguous(node), actual
	return result, nil
}

func frozenAncestor(t *tree, anchor, absent string) []any {
	if t != nil {
		if node := t.byAnchor[anchor]; node != nil {
			return []any{anchor, "present", Hash(node.Heading), t.ambiguous(node)}
		}
	}
	return []any{anchor, absent, nil, nil}
}

func validateFrozenTree(t *tree) error {
	if t.duplicate {
		return fmt.Errorf("duplicate provision identity")
	}
	for _, node := range t.byID {
		seen := map[int64]bool{}
		for p := node; p != nil; {
			if seen[p.ID] {
				return fmt.Errorf("cyclic provision ancestry")
			}
			seen[p.ID] = true
			if p.ParentID == nil {
				break
			}
			p = t.byID[*p.ParentID]
			if p == nil {
				return fmt.Errorf("missing provision ancestor")
			}
		}
	}
	return nil
}

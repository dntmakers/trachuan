package knowledge

import (
	"slices"
)

type tree struct {
	byAnchor         map[string]*Provision
	byID             map[int64]*Provision
	ambiguousAnchors map[string]bool
	duplicate        bool
}

func newTree(provisions []Provision) *tree {
	t := &tree{byAnchor: make(map[string]*Provision, len(provisions)), byID: make(map[int64]*Provision, len(provisions))}
	for i := range provisions {
		p := &provisions[i]
		if t.byAnchor[p.Anchor] != nil || t.byID[p.ID] != nil {
			t.duplicate = true
		}
		t.byAnchor[p.Anchor] = p
		t.byID[p.ID] = p
	}
	anchors := make([]string, 0, len(provisions))
	for _, p := range provisions {
		anchors = append(anchors, p.Anchor)
	}
	t.ambiguousAnchors = AmbiguousAnchors(anchors)
	return t
}

func (t *tree) lineage(n *Provision) []*Provision {
	chain := []*Provision{n}
	for current := n; current.ParentID != nil && len(chain) <= len(t.byID); {
		parent := t.byID[*current.ParentID]
		if parent == nil {
			break
		}
		chain = append(chain, parent)
		current = parent
	}
	slices.Reverse(chain)
	return chain
}

func (t *tree) ancestors(n *Provision) []Ancestor {
	chain := t.lineage(n)
	out := make([]Ancestor, 0, len(chain)-1)
	for _, p := range chain[:len(chain)-1] {
		out = append(out, Ancestor{Anchor: p.Anchor, HeadingSHA256: Hash(p.Heading)})
	}
	return out
}

func (t *tree) ambiguous(n *Provision) bool {
	for _, p := range t.lineage(n) {
		if t.ambiguousAnchors[p.Anchor] {
			return true
		}
	}
	return false
}

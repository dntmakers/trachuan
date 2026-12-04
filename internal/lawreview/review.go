package lawreview

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/retrieval"
)

type Projection struct {
	Text      string
	Ambiguous bool
}

type Document struct {
	Present, TextComplete, Baseline bool
	NumberNorm, TextSource          string
	StatusClass, StatusBasis        string
	IsCurrent, ValidityConflict     bool
	EffectiveFrom, EffectiveTo      *time.Time
	Nodes                           []retrieval.Provision
	Projections                     map[string]Projection
}

func Check(links []knowledge.ControlLawLink, documents map[string]Document) ([]knowledge.Record, error) {
	type claimKey struct {
		control               knowledge.ControlKey
		key, anchor, relation string
	}
	seen := make(map[claimKey]bool, len(links))
	records := make([]knowledge.Record, 0, len(links))
	for _, link := range links {
		key := claimKey{link.Control, link.TargetKey, link.TargetAnchor, link.RelationKind}
		if seen[key] {
			return nil, fmt.Errorf("%s: duplicate control-law claim", link.ID)
		}
		seen[key] = true
		doc, ok := documents[link.TargetKey]
		if !ok {
			return nil, fmt.Errorf("%s: law document was not frozen", link.ID)
		}
		record, err := Evaluate(link, doc)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

type ResolvedAnchor struct {
	Anchor    string
	Heading   string
	Ambiguous bool
}

type ResolvedTarget struct {
	Present         bool
	Provision       retrieval.Provision
	Ancestors       []ResolvedAnchor
	AnchorAmbiguous bool
}

func (t ResolvedTarget) AnyAnchorAmbiguous() bool {
	if t.AnchorAmbiguous {
		return true
	}
	for _, a := range t.Ancestors {
		if a.Ambiguous {
			return true
		}
	}
	return false
}

type siblingKey struct {
	parent int64
	anchor string
}

type AnchorTree struct {
	doc      Document
	byID     map[int64]retrieval.Provision
	byAnchor map[string]retrieval.Provision
	suffixed map[siblingKey]bool
}

func NewAnchorTree(doc Document) *AnchorTree {
	t := &AnchorTree{
		doc:      doc,
		byID:     make(map[int64]retrieval.Provision, len(doc.Nodes)),
		byAnchor: make(map[string]retrieval.Provision, len(doc.Nodes)),
		suffixed: make(map[siblingKey]bool),
	}
	for _, node := range doc.Nodes {
		t.byID[node.ID] = node
		t.byAnchor[node.Identity.Anchor] = node
		base, suffix := anchorBase(node.Identity.Anchor)
		if suffix {
			t.suffixed[siblingKey{parentID(node), base}] = true
		}
	}
	return t
}

func (t *AnchorTree) Resolve(anchor string) (ResolvedTarget, error) {
	if !t.doc.Present {
		return ResolvedTarget{Ancestors: []ResolvedAnchor{}}, nil
	}
	target, found := t.byAnchor[anchor]
	if !found {
		return ResolvedTarget{Ancestors: []ResolvedAnchor{}}, nil
	}
	chain := []retrieval.Provision{target}
	seen := map[int64]bool{target.ID: true}
	for p := target; p.ParentID != nil; {
		parent, ok := t.byID[*p.ParentID]
		if !ok || seen[parent.ID] {
			return ResolvedTarget{}, fmt.Errorf("invalid provision ancestry")
		}
		seen[parent.ID] = true
		chain = append(chain, parent)
		p = parent
	}
	slices.Reverse(chain)
	ancestors := make([]ResolvedAnchor, 0, len(chain)-1)
	for _, node := range chain[:len(chain)-1] {
		ancestors = append(ancestors, ResolvedAnchor{
			Anchor:    node.Identity.Anchor,
			Heading:   node.Heading,
			Ambiguous: t.isAmbiguous(node),
		})
	}
	return ResolvedTarget{
		Present:         true,
		Provision:       target,
		Ancestors:       ancestors,
		AnchorAmbiguous: t.isAmbiguous(target),
	}, nil
}

func (t *AnchorTree) isAmbiguous(node retrieval.Provision) bool {
	base, suffix := anchorBase(node.Identity.Anchor)
	return suffix || t.suffixed[siblingKey{parentID(node), base}]
}

func parentID(node retrieval.Provision) int64 {
	if node.ParentID == nil {
		return 0
	}
	return *node.ParentID
}

func AnchorHasSuffix(anchor string) bool {
	_, suffix := anchorBase(anchor)
	return suffix
}

type TargetFacts struct {
	DocumentPresent  bool
	TextComplete     bool
	BaselineServed   bool
	NumberNorm       string
	TextSource       string
	TargetPresent    bool
	Text             string
	Heading          string
	Ancestors        []ResolvedAnchor
	AnchorAmbiguous  bool
	OwnText          string
	OwnTextAmbiguous bool
}

func (f TargetFacts) anyAnchorAmbiguous() bool {
	if f.AnchorAmbiguous {
		return true
	}
	for _, a := range f.Ancestors {
		if a.Ambiguous {
			return true
		}
	}
	return false
}

func documentAvailable(present, textComplete, baseline bool, targetKey, targetAnchor string) bool {
	return present && textComplete && !baseline && retrieval.ValidReadHandle(targetKey+"#"+targetAnchor)
}

func TargetAvailable(targetKey, targetAnchor string, target TargetFacts) bool {
	return documentAvailable(target.DocumentPresent, target.TextComplete, target.BaselineServed, targetKey, targetAnchor) && target.TargetPresent
}

func BuildTargetDepends(targetKey, targetAnchor string, target TargetFacts) (knowledge.ProvisionDepends, string, string) {
	if !TargetAvailable(targetKey, targetAnchor, target) {
		return knowledge.ProvisionDepends{}, "", "2"
	}
	if target.anyAnchorAmbiguous() || target.OwnTextAmbiguous {
		return knowledge.ProvisionDepends{}, "", "3"
	}
	ancestors := make([]knowledge.Ancestor, 0, len(target.Ancestors))
	for _, node := range target.Ancestors {
		ancestors = append(ancestors, knowledge.Ancestor{Anchor: node.Anchor, HeadingSHA256: knowledge.Hash(node.Heading)})
	}
	return knowledge.ProvisionDepends{
		NumberNorm:    target.NumberNorm,
		TextSource:    target.TextSource,
		TextSHA256:    knowledge.Hash(target.Text),
		HeadingSHA256: knowledge.Hash(target.Heading),
		Ancestors:     ancestors,
	}, knowledge.Hash(target.OwnText), ""
}

func CheckTargetDepends(link knowledge.ControlLawLink, target TargetFacts) string {
	dep, ownSHA, staleReason := BuildTargetDepends(link.TargetKey, link.TargetAnchor, target)
	if staleReason != "" {
		return staleReason
	}
	want := link.TargetDepends
	if link.Contract != knowledge.ContractVersion || want.NumberNorm != dep.NumberNorm || want.TextSource != dep.TextSource || want.TextSHA256 != dep.TextSHA256 || want.HeadingSHA256 != dep.HeadingSHA256 || !slices.Equal(want.Ancestors, dep.Ancestors) || link.TargetOwnSHA256 != ownSHA {
		return "4"
	}
	return ""
}

func CheckTargetQuote(link knowledge.ControlLawLink, ownText string) error {
	if !strings.Contains(ownText, link.Quote) {
		return fmt.Errorf("%s: quote is not in target own text", link.ID)
	}
	return nil
}

func EvaluateTarget(link knowledge.ControlLawLink, target TargetFacts) (knowledge.Record, error) {
	record := knowledge.Record{ID: link.ID, Kind: "control_law_link", TargetKey: link.TargetKey, Outcome: knowledge.OutcomeStale}
	if reason := CheckTargetDepends(link, target); reason != "" {
		record.Reason = reason
		return record, nil
	}
	if err := CheckTargetQuote(link, target.OwnText); err != nil {
		return record, err
	}
	record.Outcome, record.Reason = knowledge.OutcomeApplied, ""
	return record, nil
}

func Evaluate(link knowledge.ControlLawLink, doc Document) (knowledge.Record, error) {
	facts := TargetFacts{
		DocumentPresent: doc.Present,
		TextComplete:    doc.TextComplete,
		BaselineServed:  doc.Baseline,
		NumberNorm:      doc.NumberNorm,
		TextSource:      doc.TextSource,
	}
	if !documentAvailable(doc.Present, doc.TextComplete, doc.Baseline, link.TargetKey, link.TargetAnchor) {
		return EvaluateTarget(link, facts)
	}
	resolved, err := NewAnchorTree(doc).Resolve(link.TargetAnchor)
	if err != nil {
		return knowledge.Record{ID: link.ID, Kind: "control_law_link", TargetKey: link.TargetKey, Outcome: knowledge.OutcomeStale}, fmt.Errorf("invalid provision ancestry for %s", link.ID)
	}
	if !resolved.Present {
		return EvaluateTarget(link, facts)
	}
	facts.TargetPresent = true
	facts.Text = resolved.Provision.Text
	facts.Heading = resolved.Provision.Heading
	facts.Ancestors = resolved.Ancestors
	facts.AnchorAmbiguous = resolved.AnyAnchorAmbiguous()
	if !facts.AnchorAmbiguous {
		projection, ok := doc.Projections[link.TargetAnchor]
		if !ok {
			own, gaps := retrieval.OwnText(doc.Nodes, resolved.Provision)
			projection = Projection{Text: own, Ambiguous: len(gaps) != 0}
		}
		facts.OwnText = projection.Text
		facts.OwnTextAmbiguous = projection.Ambiguous
	}
	return EvaluateTarget(link, facts)
}

func anchorBase(anchor string) (string, bool) {
	at := strings.LastIndexByte(anchor, '~')
	if at < 0 || at == len(anchor)-1 || strings.Trim(anchor[at+1:], "0123456789") != "" {
		return anchor, false
	}
	return anchor[:at], true
}

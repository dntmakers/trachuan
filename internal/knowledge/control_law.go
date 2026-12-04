package knowledge

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/lawkey"
	"danny.vn/trachuan/internal/releasechanges"
	"gopkg.in/yaml.v3"
)

type ControlKey struct {
	Code     string `json:"code"`
	Version  string `json:"version"`
	Citation string `json:"citation"`
}

type ControlRecord struct {
	ID          ControlKey  `json:"id"`
	ControlKind string      `json:"control_kind"`
	Parent      *ControlKey `json:"parent"`
	Path        []string    `json:"path"`
	Ordinal     int         `json:"ordinal"`
	Title       string      `json:"title"`
	Status      string      `json:"status"`
	Supersedes  *ControlKey `json:"supersedes"`
	Amends      *ControlKey `json:"amends"`
}

func ControlSHA256(record ControlRecord) (string, error) {
	if record.Path == nil {
		record.Path = []string{}
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encode control: %w", err)
	}
	canonical, err := releasechanges.CanonicalPayload(raw)
	if err != nil {
		return "", fmt.Errorf("canonicalize control: %w", err)
	}
	return Hash(canonical), nil
}

type ControlLawLink struct {
	ID                                           string
	Position                                     int
	Control                                      ControlKey
	TargetKey, TargetAnchor, RelationKind, Quote string
	Contract                                     int
	TargetDepends                                ProvisionDepends
	TargetOwnSHA256, ControlSHA256               string
	Reviewed                                     Reviewed
}

type controlLawIdentity struct {
	control                               ControlKey
	targetKey, targetAnchor, relationKind string
}

var controlLawTextSources = []string{"source_tree", "html_transcription", "pdf_text", "ocr", "none"}
var controlKeyValidator = businesskey.New()

func ParseControlLawDrafts(data []byte) ([]ControlLawLink, error) {
	p := &parser{draft: true}
	root, err := decodeSequence(data, p)
	if err != nil || root == nil {
		return nil, err
	}
	rules := newStructure(p)
	rules.ordered = false
	drafts := make([]ControlLawLink, 0, len(root.Content))
	for position, node := range root.Content {
		before := len(p.problems)
		at := fmt.Sprintf("entry %d", position)
		if node.Kind != yaml.MappingNode {
			p.add("%s: must be a mapping", at)
			continue
		}
		id, kind := "", peek(node, "kind")
		if n := lookup(node, "id"); n != nil && n.ShortTag() == "!!str" {
			if idPattern.MatchString(n.Value) {
				at = n.Value
			}
			id = n.Value
			rules.id(at, id)
		}
		if kind != "control_law_link" {
			p.add("%s: kind must be control_law_link", at)
			collapseEntryProblems(p, before, at)
			continue
		}
		m := p.fields(at, node, "id", "kind", "target", "claim", "evidence", "reviewed")
		p.text(at+".id", m["id"])
		link := p.controlLawBody(at, m)
		link.ID, link.Position, link.Reviewed = id, position, p.reviewed(at+".reviewed", m["reviewed"])
		if len(p.problems) == before {
			rules.controlLaw(at, link)
		}
		if len(p.problems) == before {
			drafts = append(drafts, link)
		} else {
			collapseEntryProblems(p, before, at)
		}
	}
	if len(p.problems) > 0 {
		return nil, &ValidationError{Problems: p.problems}
	}
	if len(drafts) > 1 {
		firstCountry, _, _ := strings.Cut(drafts[0].TargetKey, ":")
		for _, d := range drafts[1:] {
			cc, _, _ := strings.Cut(d.TargetKey, ":")
			if cc != firstCountry {
				return nil, invalid("drafts must belong to one country")
			}
		}
	}
	return drafts, nil
}

func collapseEntryProblems(p *parser, before int, at string) {
	if len(p.problems) <= before+1 {
		return
	}
	parts := make([]string, 0, len(p.problems)-before)
	prefixColon := at + ": "
	prefixDot := at + "."
	for _, prob := range p.problems[before:] {
		switch {
		case strings.HasPrefix(prob, prefixColon):
			parts = append(parts, strings.TrimPrefix(prob, prefixColon))
		case strings.HasPrefix(prob, prefixDot):
			parts = append(parts, strings.TrimPrefix(prob, prefixDot))
		default:
			parts = append(parts, prob)
		}
	}
	p.problems[before] = at + ": " + strings.Join(parts, "; ")
	p.problems = p.problems[:before+1]
}

func (p *parser) controlLawBody(at string, m map[string]*yaml.Node) ControlLawLink {
	target := p.fields(at+".target", m["target"], "key", "anchor")
	claim := p.fields(at+".claim", m["claim"], "control", "relation_kind")
	control := p.fields(at+".claim.control", claim["control"], "code", "version", "citation")
	evidence := p.fields(at+".evidence", m["evidence"], "quote")
	var targetKey string
	if p.country != "" {
		targetKey = p.key(at+".target.key", target["key"])
	} else {
		targetKey = p.anyCountryKey(at+".target.key", target["key"])
	}
	link := ControlLawLink{
		Control:      ControlKey{Code: p.text(at+".claim.control.code", control["code"]), Version: p.text(at+".claim.control.version", control["version"]), Citation: p.text(at+".claim.control.citation", control["citation"])},
		TargetKey:    targetKey,
		TargetAnchor: p.anchor(at+".target.anchor", target["anchor"]),
		RelationKind: p.oneOf(at+".claim.relation_kind", claim["relation_kind"], []string{"related"}),
		Quote:        p.length(at+".evidence.quote", evidence["quote"], 10, 200),
	}
	if !utf8.ValidString(link.Quote) || strings.ContainsRune(link.Quote, 0) {
		p.add("%s.evidence.quote: invalid encoding", at)
	}
	if !controlKeyValidator.Valid(link.Control.Code, link.Control.Version, link.Control.Citation) {
		p.add("%s.claim.control: invalid control identity", at)
	}
	if p.draft {
		if !validDraftDocumentKey(link.TargetKey) {
			p.add("%s.target.key: invalid law document key", at)
		}
	} else if !lawkey.DocumentKey(link.TargetKey) {
		p.add("%s.target.key: invalid law document key", at)
	}
	return link
}

func validDraftDocumentKey(key string) bool {
	cc, rest, ok := strings.Cut(key, ":")
	if !ok || !countryPattern.MatchString(cc) || rest == "" || !utf8.ValidString(key) || strings.ContainsAny(key, "#/?\\") {
		return false
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (p *parser) anyCountryKey(at string, n *yaml.Node) string {
	value := p.text(at, n)
	if n != nil && n.ShortTag() == "!!str" {
		cc, rest, ok := strings.Cut(value, ":")
		if !ok || !countryPattern.MatchString(cc) || rest == "" || strings.ContainsFunc(value, unicode.IsSpace) {
			p.add("%s: key must start with a country code", at)
		}
	}
	return value
}

func (p *parser) controlLaw(at string, m map[string]*yaml.Node) ControlLawLink {
	link := p.controlLawBody(at, m)
	depends := p.fields(at+".depends", m["depends"], "contract", "target", "target_own_sha256", "control_sha256")
	link.Contract = p.positive(at+".depends.contract", depends["contract"])
	link.TargetDepends = p.provision(at+".depends.target", depends["target"])
	link.TargetOwnSHA256 = p.hash(at+".depends.target_own_sha256", depends["target_own_sha256"])
	link.ControlSHA256 = p.hash(at+".depends.control_sha256", depends["control_sha256"])
	if !slices.Contains(controlLawTextSources, link.TargetDepends.TextSource) {
		p.add("%s.depends.target.text_source: invalid text source", at)
	}
	return link
}

func (s *structure) controlLaw(at string, link ControlLawLink) {
	s.batch(at, link.Reviewed)
	identity := controlLawIdentity{link.Control, link.TargetKey, link.TargetAnchor, link.RelationKind}
	if s.controlLaws[identity] {
		s.p.add("%s: same identity as an earlier entry", at)
	}
	s.controlLaws[identity] = true
}

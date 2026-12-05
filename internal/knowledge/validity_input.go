package knowledge

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var validityFields = []string{"status_class", "eff_from", "eff_to"}

func (p *parser) optionalFields(at string, n *yaml.Node, required, optional []string) map[string]*yaml.Node {
	names := append([]string{}, required...)
	if n != nil && n.Kind == yaml.MappingNode {
		for _, name := range optional {
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == name {
					names = append(names, name)
					break
				}
			}
		}
	}
	return p.fields(at, n, names...)
}

func (p *parser) validity(at string, m map[string]*yaml.Node) ValidityClaim {
	target := p.fields(at+".target", m["target"], "key", "anchor")
	claim := p.optionalFields(at+".claim", m["claim"], []string{"status_class"}, []string{"eff_from", "eff_to"})
	depends := p.fields(at+".depends", m["depends"], "contract", "target", "evidence")
	c := ValidityClaim{
		TargetKey: p.key(at+".target.key", target["key"]), TargetAnchor: p.anchor(at+".target.anchor", target["anchor"]),
		StatusClass: p.oneOf(at+".claim.status_class", claim["status_class"], []string{"in_force", "partial", "expired", "not_yet", "suspended", "unknown"}),
		Contract:    p.positive(at+".depends.contract", depends["contract"]), TargetDepends: p.provision(at+".depends.target", depends["target"]),
	}
	if n := claim["eff_from"]; n != nil {
		value := p.date(at+".claim.eff_from", n)
		c.EffFrom = &value
	}
	if n := claim["eff_to"]; n != nil {
		value := p.date(at+".claim.eff_to", n)
		c.EffTo = &value
	}
	for _, date := range []*string{c.EffFrom, c.EffTo} {
		if date != nil && strings.HasPrefix(*date, "0000-") {
			p.add("%s.claim: year must be nonzero", at)
		}
	}
	if c.EffFrom == nil && c.EffTo == nil {
		p.add("%s.claim: at least one date is required", at)
	}
	if c.EffFrom != nil && c.EffTo != nil && *c.EffFrom >= *c.EffTo {
		p.add("%s.claim: eff_from must precede eff_to", at)
	}
	list, deps := m["evidence"], depends["evidence"]
	if list == nil || list.Kind != yaml.SequenceNode || len(list.Content) < 1 || len(list.Content) > 3 {
		p.add("%s.evidence: must contain one to three sources", at)
	} else {
		for i, n := range list.Content {
			c.Evidence = append(c.Evidence, p.validityEvidence(fmt.Sprintf("%s.evidence[%d]", at, i), n))
		}
	}
	if deps == nil || deps.Kind != yaml.SequenceNode || len(deps.Content) != len(c.Evidence) {
		p.add("%s.depends.evidence: must align with evidence", at)
	} else {
		for i, n := range deps.Content {
			c.Evidence[i].Depends = p.provision(fmt.Sprintf("%s.depends.evidence[%d]", at, i), n)
		}
	}
	covered := map[string]bool{}
	for _, source := range c.Evidence {
		for _, field := range source.Fields {
			if covered[field] {
				p.add("%s.evidence: duplicate field %s", at, field)
			}
			covered[field] = true
		}
		for _, field := range []string{"eff_from", "eff_to"} {
			_, exists := source.Dates[field]
			if exists != slices.Contains(source.Fields, field) {
				p.add("%s.evidence: dates must match assigned fields", at)
			}
		}
	}
	for _, field := range validityFields {
		wanted := field == "status_class" || field == "eff_from" && c.EffFrom != nil || field == "eff_to" && c.EffTo != nil
		if covered[field] != wanted {
			p.add("%s.evidence: field coverage for %s", at, field)
		}
	}
	sort.Slice(c.Evidence, func(i, j int) bool {
		a, b := c.Evidence[i], c.Evidence[j]
		ai, bi := 3, 3
		if len(a.Fields) > 0 {
			ai = slices.Index(validityFields, a.Fields[0])
		}
		if len(b.Fields) > 0 {
			bi = slices.Index(validityFields, b.Fields[0])
		}
		if ai != bi {
			return ai < bi
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		return a.Anchor < b.Anchor
	})
	return c
}

func (p *parser) validityEvidence(at string, n *yaml.Node) ValidityEvidence {
	m := p.fields(at, n, "key", "anchor", "fields", "quote", "dates")
	e := ValidityEvidence{Key: p.key(at+".key", m["key"]), Anchor: p.anchor(at+".anchor", m["anchor"]), Quote: p.length(at+".quote", m["quote"], 10, 200), Dates: map[string]string{}}
	list := m["fields"]
	if list == nil || list.Kind != yaml.SequenceNode || len(list.Content) == 0 || len(list.Content) > 3 {
		p.add("%s.fields: must contain one to three fields", at)
	} else {
		for _, field := range list.Content {
			value := p.oneOf(at+".fields", field, validityFields)
			if slices.Contains(validityFields, value) {
				e.Fields = append(e.Fields, value)
			}
		}
		sort.Slice(e.Fields, func(i, j int) bool {
			return slices.Index(validityFields, e.Fields[i]) < slices.Index(validityFields, e.Fields[j])
		})
	}
	dates := p.optionalFields(at+".dates", m["dates"], nil, []string{"eff_from", "eff_to"})
	for _, field := range []string{"eff_from", "eff_to"} {
		if node := dates[field]; node != nil {
			e.Dates[field] = p.text(at+".dates."+field, node)
		}
	}
	return e
}

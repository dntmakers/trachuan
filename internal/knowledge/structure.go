package knowledge

type effectPair struct{ actingKey, actingAnchor, targetKey, targetAnchor string }

type relationIdentity struct{ actingKey, targetKey, kind string }

type decisionIdentity struct {
	finding, fingerprint, firstRel string
	semantics                      int
}

type batchUse struct{ read, of, count int }

type structure struct {
	p               *parser
	version         string
	validityTargets map[[2]string]bool
	ordered         bool
	lastID          string
	seen            map[string]bool
	effects         map[effectPair]string
	relations       map[relationIdentity]bool
	decisions       map[decisionIdentity]bool
	batches         map[string]*batchUse
	controlLaws     map[controlLawIdentity]bool
}

func newStructure(p *parser) *structure {
	return &structure{p: p, ordered: true, seen: map[string]bool{}, effects: map[effectPair]string{}, relations: map[relationIdentity]bool{}, decisions: map[decisionIdentity]bool{}, batches: map[string]*batchUse{}, controlLaws: map[controlLawIdentity]bool{}}
}

func (s *structure) id(at, id string) {
	switch {
	case !idPattern.MatchString(id):
		s.p.add("%s: invalid id", at)
		return
	case s.seen[id]:
		s.p.add("%s: duplicate id", at)
	case s.ordered && id < s.lastID:
		s.p.add("%s: entries must be in id order", at)
	}
	s.seen[id] = true
	if id > s.lastID {
		s.lastID = id
	}
}

func (s *structure) decision(at string, d ReviewDecision) {
	identity := decisionIdentity{d.Finding, d.Fingerprint, d.FirstRel, d.Semantics}
	if s.decisions[identity] {
		s.p.add("%s: same decision as an earlier entry", at)
	}
	s.decisions[identity] = true
	s.batch(at, d.Reviewed)
}

func (s *structure) claim(at string, c Claim) {
	s.batch(at, c.Reviewed)
	if c.Kind == KindRelation {
		identity := relationIdentity{c.ActingKey, c.TargetKey, c.RelationKind}
		if s.relations[identity] {
			s.p.add("%s: same identity as an earlier entry", at)
		}
		s.relations[identity] = true
		return
	}
	pair := effectPair{c.ActingKey, c.ActingAnchor, c.TargetKey, c.TargetAnchor}
	switch previous, found := s.effects[pair]; {
	case !found:
		s.effects[pair] = c.RelationKind
	case previous == c.RelationKind:
		s.p.add("%s: same identity as an earlier entry", at)
	default:
		s.p.add("%s: same provisions as an earlier entry with different kinds", at)
	}
}

func (s *structure) validity(at string, c ValidityClaim) {
	if s.validityTargets == nil {
		s.validityTargets = map[[2]string]bool{}
	}
	target := [2]string{c.TargetKey, c.TargetAnchor}
	if s.validityTargets[target] {
		s.p.add("%s: duplicate target", at)
	}
	s.validityTargets[target] = true
	s.batch(at, c.Reviewed)
}

func (s *structure) batch(at string, r Reviewed) {
	if r.Batch == "" {
		return
	}
	use := s.batches[r.Batch]
	if use == nil {
		use = &batchUse{read: r.SampleRead, of: r.SampleOf}
		s.batches[r.Batch] = use
	}
	use.count++
	if use.read != r.SampleRead || use.of != r.SampleOf {
		if s.p.draft {
			s.p.add("%s.reviewed.batch: disagrees on its sample numbers", at)
		} else {
			s.p.add("%s: batch %q disagrees on its sample numbers", at, r.Batch)
		}
	}
	if use.count > use.of {
		if s.p.draft {
			s.p.add("%s.reviewed.batch: has more entries than sample_of", at)
		} else {
			s.p.add("%s: batch %q has more entries than sample_of", at, r.Batch)
		}
	}
}

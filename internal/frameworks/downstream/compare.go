package downstream

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

type versionLineagePair struct {
	successor   VersionKey
	predecessor VersionKey
}

type controlLineagePair struct {
	successor   ControlKey
	predecessor ControlKey
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalControlKeyPtr(a, b *ControlKey) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalControlText(a, b *ControlText) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.TitleOriginal == b.TitleOriginal &&
		a.Body == b.Body &&
		slices.Equal(a.Notes, b.Notes) &&
		slices.Equal(a.Tables, b.Tables)
}

func copyVersionKey(k VersionKey) *VersionKey {
	v := k
	return &v
}

func copyControlKey(k ControlKey) *ControlKey {
	c := k
	return &c
}

func copyEdgeTarget(t EdgeTarget) *EdgeTarget {
	out := EdgeTarget{}
	if t.Control != nil {
		c := *t.Control
		out.Control = &c
	}
	if t.Law != nil {
		l := *t.Law
		out.Law = &l
	}
	return &out
}

func compareVersions(prev, curr []VersionRecord) ([]ChangeRecord, map[VersionKey]string, map[VersionKey]string) {
	prevMap := make(map[VersionKey]VersionRecord, len(prev))
	prevAccess := make(map[VersionKey]string, len(prev))
	for _, v := range prev {
		prevMap[v.ID] = v
		prevAccess[v.ID] = v.Access
	}
	currMap := make(map[VersionKey]VersionRecord, len(curr))
	currAccess := make(map[VersionKey]string, len(curr))
	for _, v := range curr {
		currMap[v.ID] = v
		currAccess[v.ID] = v.Access
	}

	var out []ChangeRecord
	for id, c := range currMap {
		p, ok := prevMap[id]
		if !ok {
			out = append(out, ChangeRecord{Kind: ChangeVersionAdded, VersionID: copyVersionKey(id)})
			continue
		}
		var fields []string
		var access *AccessChange
		if p.Access != c.Access {
			fields = append(fields, "access")
			access = &AccessChange{Before: p.Access, After: c.Access}
		}
		if p.Language != c.Language {
			fields = append(fields, "language")
		}
		if p.LicenceKind != c.LicenceKind {
			fields = append(fields, "licence_kind") //nolint:misspell // Field name matches design.
		}
		if !equalStringPtr(p.LicenceURL, c.LicenceURL) {
			fields = append(fields, "licence_url") //nolint:misspell // Field name matches design.
		}
		if p.Name != c.Name {
			fields = append(fields, "name")
		}
		if p.Ordinal != c.Ordinal {
			fields = append(fields, "ordinal")
		}
		if p.Publisher != c.Publisher {
			fields = append(fields, "publisher")
		}
		if !equalStringPtr(p.Released, c.Released) {
			fields = append(fields, "released")
		}
		if len(fields) > 0 {
			slices.Sort(fields)
			out = append(out, ChangeRecord{
				Kind:      ChangeVersionChanged,
				VersionID: copyVersionKey(id),
				Fields:    fields,
				Access:    access,
			})
		}
	}
	for id := range prevMap {
		if _, ok := currMap[id]; !ok {
			out = append(out, ChangeRecord{Kind: ChangeVersionRemoved, VersionID: copyVersionKey(id)})
		}
	}

	out = append(out, diffVersionLineage(ChangeVersionSuperseded, prev, curr, func(v VersionRecord) *VersionKey { return v.Supersedes })...)
	out = append(out, diffVersionLineage(ChangeVersionAmended, prev, curr, func(v VersionRecord) *VersionKey { return v.Amends })...)
	return out, prevAccess, currAccess
}

func diffVersionLineage(kind string, prev, curr []VersionRecord, pick func(VersionRecord) *VersionKey) []ChangeRecord {
	prevSet := map[versionLineagePair]bool{}
	for _, v := range prev {
		if pred := pick(v); pred != nil {
			prevSet[versionLineagePair{successor: v.ID, predecessor: *pred}] = true
		}
	}
	currSet := map[versionLineagePair]bool{}
	for _, v := range curr {
		if pred := pick(v); pred != nil {
			currSet[versionLineagePair{successor: v.ID, predecessor: *pred}] = true
		}
	}
	var out []ChangeRecord
	for pair := range currSet {
		if !prevSet[pair] {
			out = append(out, ChangeRecord{
				Kind:               kind,
				VersionSuccessor:   copyVersionKey(pair.successor),
				VersionPredecessor: copyVersionKey(pair.predecessor),
				Change:             LineageAdded,
			})
		}
	}
	for pair := range prevSet {
		if !currSet[pair] {
			out = append(out, ChangeRecord{
				Kind:               kind,
				VersionSuccessor:   copyVersionKey(pair.successor),
				VersionPredecessor: copyVersionKey(pair.predecessor),
				Change:             LineageRemoved,
			})
		}
	}
	return out
}

func compareControls(prev, curr []ControlRecord, prevAccess, currAccess map[VersionKey]string) []ChangeRecord {
	prevMap := make(map[ControlKey]ControlRecord, len(prev))
	for _, c := range prev {
		prevMap[c.ID] = c
	}
	currMap := make(map[ControlKey]ControlRecord, len(curr))
	for _, c := range curr {
		currMap[c.ID] = c
	}

	var out []ChangeRecord
	for id, c := range currMap {
		p, ok := prevMap[id]
		if !ok {
			out = append(out, ChangeRecord{Kind: ChangeControlAdded, ControlID: copyControlKey(id)})
			continue
		}
		var fields []string
		if p.ControlKind != c.ControlKind {
			fields = append(fields, "control_kind")
		}
		if p.Ordinal != c.Ordinal {
			fields = append(fields, "ordinal")
		}
		if !equalControlKeyPtr(p.Parent, c.Parent) {
			fields = append(fields, "parent")
		}
		if p.Status != c.Status {
			fields = append(fields, "status")
		}
		vk := VersionKey{Code: id.Code, Version: id.Version}
		if prevAccess[vk] == AccessFree && currAccess[vk] == AccessFree && !equalControlText(p.Text, c.Text) {
			fields = append(fields, "text")
		}
		if p.Title != c.Title {
			fields = append(fields, "title")
		}
		if len(fields) > 0 {
			slices.Sort(fields)
			out = append(out, ChangeRecord{
				Kind:      ChangeControlChanged,
				ControlID: copyControlKey(id),
				Fields:    fields,
			})
		}
	}
	for id := range prevMap {
		if _, ok := currMap[id]; !ok {
			out = append(out, ChangeRecord{Kind: ChangeControlRemoved, ControlID: copyControlKey(id)})
		}
	}

	out = append(out, diffControlLineage(ChangeControlSuperseded, prev, curr, func(c ControlRecord) *ControlKey { return c.Supersedes })...)
	out = append(out, diffControlLineage(ChangeControlAmended, prev, curr, func(c ControlRecord) *ControlKey { return c.Amends })...)
	return out
}

func diffControlLineage(kind string, prev, curr []ControlRecord, pick func(ControlRecord) *ControlKey) []ChangeRecord {
	prevSet := map[controlLineagePair]bool{}
	for _, c := range prev {
		if pred := pick(c); pred != nil {
			prevSet[controlLineagePair{successor: c.ID, predecessor: *pred}] = true
		}
	}
	currSet := map[controlLineagePair]bool{}
	for _, c := range curr {
		if pred := pick(c); pred != nil {
			currSet[controlLineagePair{successor: c.ID, predecessor: *pred}] = true
		}
	}
	var out []ChangeRecord
	for pair := range currSet {
		if !prevSet[pair] {
			out = append(out, ChangeRecord{
				Kind:               kind,
				ControlSuccessor:   copyControlKey(pair.successor),
				ControlPredecessor: copyControlKey(pair.predecessor),
				Change:             LineageAdded,
			})
		}
	}
	for pair := range prevSet {
		if !currSet[pair] {
			out = append(out, ChangeRecord{
				Kind:               kind,
				ControlSuccessor:   copyControlKey(pair.successor),
				ControlPredecessor: copyControlKey(pair.predecessor),
				Change:             LineageRemoved,
			})
		}
	}
	return out
}

func compareEdges(prev, curr []EdgeRecord) []ChangeRecord {
	prevMap := make(map[edgeOrderKey]EdgeRecord, len(prev))
	for _, e := range prev {
		prevMap[makeEdgeOrderKey(e.From, e.To, e.Relation, e.Source)] = e
	}
	currMap := make(map[edgeOrderKey]EdgeRecord, len(curr))
	for _, e := range curr {
		currMap[makeEdgeOrderKey(e.From, e.To, e.Relation, e.Source)] = e
	}

	var out []ChangeRecord
	for key, c := range currMap {
		p, ok := prevMap[key]
		if !ok {
			out = append(out, ChangeRecord{
				Kind:     ChangeEdgeAdded,
				EdgeKind: c.EdgeKind,
				From:     copyControlKey(c.From),
				To:       copyEdgeTarget(c.To),
				Relation: c.Relation,
				Source:   c.Source,
			})
			continue
		}
		var fields []string
		if !equalStringPtr(p.Evidence, c.Evidence) {
			fields = append(fields, "evidence")
		}
		if p.Resolved != c.Resolved {
			fields = append(fields, "resolved")
		}
		if len(fields) > 0 {
			slices.Sort(fields)
			out = append(out, ChangeRecord{
				Kind:     ChangeEdgeChanged,
				EdgeKind: c.EdgeKind,
				From:     copyControlKey(c.From),
				To:       copyEdgeTarget(c.To),
				Relation: c.Relation,
				Source:   c.Source,
				Fields:   fields,
			})
		}
	}
	for key, p := range prevMap {
		if _, ok := currMap[key]; !ok {
			out = append(out, ChangeRecord{
				Kind:     ChangeEdgeRemoved,
				EdgeKind: p.EdgeKind,
				From:     copyControlKey(p.From),
				To:       copyEdgeTarget(p.To),
				Relation: p.Relation,
				Source:   p.Source,
			})
		}
	}
	return out
}

func Compare(previous *Identity, current Identity) (Changes, error) {
	if err := ValidateIdentity(current); err != nil {
		return Changes{}, fmt.Errorf("invalid current identity: %w", err)
	}
	if previous == nil {
		return Changes{
			Header: ChangesHeader{
				Version:  FormatVersion,
				Rel:      current.Header.Rel,
				Previous: nil,
				Baseline: true,
			},
		}, nil
	}
	hasher := sha256.New()
	if err := WriteIdentity(hasher, *previous); err != nil {
		return Changes{}, fmt.Errorf("invalid previous identity: %w", err)
	}
	if previous.Header.Rel == current.Header.Rel {
		return Changes{}, fmt.Errorf("previous and current rel must differ")
	}

	versionChanges, prevAccess, currAccess := compareVersions(previous.Versions, current.Versions)
	controlChanges := compareControls(previous.Controls, current.Controls, prevAccess, currAccess)
	edgeChanges := compareEdges(previous.Edges, current.Edges)

	records := make([]ChangeRecord, 0, len(versionChanges)+len(controlChanges)+len(edgeChanges))
	records = append(records, versionChanges...)
	records = append(records, controlChanges...)
	records = append(records, edgeChanges...)
	if len(records) == 0 {
		records = nil
	} else {
		slices.SortFunc(records, compareChangeRecord)
	}

	out := Changes{
		Header: ChangesHeader{
			Version: FormatVersion,
			Rel:     current.Header.Rel,
			Previous: &PreviousRelease{
				Rel:            previous.Header.Rel,
				IdentitySHA256: hex.EncodeToString(hasher.Sum(nil)),
			},
			Baseline: false,
		},
		Records: records,
	}
	if err := ValidateChanges(out); err != nil {
		return Changes{}, err
	}
	return out, nil
}

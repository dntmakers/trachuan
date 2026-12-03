package linkcheck

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawreview"
)

const (
	StaleControlAbsent     = 1
	StaleLawUnavailable    = 2
	StaleLawAmbiguous      = 3
	StaleDependencyChanged = 4
)

type StaleEntry struct {
	ID             string     `json:"id"`
	Reason         int        `json:"reason"`
	Version        VersionKey `json:"version"`
	VersionPresent bool       `json:"version_present"`
}

type AdmittedEdge struct {
	EntryID     string               `json:"entry_id"`
	Control     knowledge.ControlKey `json:"control"`
	LawCountry  string               `json:"law_country"`
	DocumentKey string               `json:"document_key"`
	Anchor      string               `json:"anchor"`
	Relation    string               `json:"relation"`
	Quote       string               `json:"quote"`
}

type Result struct {
	Records []knowledge.Record `json:"records"`
	Stale   []StaleEntry       `json:"stale"`
	Edges   []AdmittedEdge     `json:"edges"`
}

type scopedLink struct {
	country string
	link    knowledge.ControlLawLink
}

type claimIdentity struct {
	control  knowledge.ControlKey
	key      string
	anchor   string
	relation string
}

func Check(links map[string][]knowledge.ControlLawLink, controls Controls, law map[string]lawinput.Projection) (Result, error) {
	projections := make(map[string]map[targetKey]lawinput.ProjectedTarget, len(law))
	lawCountries := sortedMapKeys(law)
	for _, country := range lawCountries {
		if !validCountry(country) {
			return Result{}, fmt.Errorf("invalid law country")
		}
		indexed, err := indexProjection(country, law[country])
		if err != nil {
			return Result{}, err
		}
		projections[country] = indexed
	}

	linkCountries := sortedMapKeys(links)
	var entries []scopedLink
	for _, country := range linkCountries {
		if !validCountry(country) {
			return Result{}, fmt.Errorf("invalid link country")
		}
		countryLinks := links[country]
		if len(countryLinks) == 0 {
			continue
		}
		if _, ok := projections[country]; !ok {
			return Result{}, fmt.Errorf("missing law projection for country %s", country)
		}
		for _, link := range countryLinks {
			if err := validateLink(country, link); err != nil {
				return Result{}, err
			}
			entries = append(entries, scopedLink{country: country, link: link})
		}
	}

	slices.SortFunc(entries, compareScopedLinks)

	seenIDs := make(map[string]bool, len(entries))
	seenClaims := make(map[claimIdentity]bool, len(entries))
	resolvedTargets := make([]lawinput.ProjectedTarget, len(entries))
	for i, entry := range entries {
		if seenIDs[entry.link.ID] {
			return Result{}, fmt.Errorf("%s: duplicate entry id", entry.link.ID)
		}
		seenIDs[entry.link.ID] = true
		claim := claimIdentity{
			control:  entry.link.Control,
			key:      entry.link.TargetKey,
			anchor:   entry.link.TargetAnchor,
			relation: entry.link.RelationKind,
		}
		if seenClaims[claim] {
			return Result{}, fmt.Errorf("%s: duplicate control-law claim", entry.link.ID)
		}
		seenClaims[claim] = true
		target, ok := projections[entry.country][targetKey{documentKey: entry.link.TargetKey, anchor: entry.link.TargetAnchor}]
		if !ok {
			return Result{}, fmt.Errorf("%s: law target %s#%s missing from projection", entry.link.ID, entry.link.TargetKey, entry.link.TargetAnchor)
		}
		resolvedTargets[i] = target
	}

	result := Result{
		Records: make([]knowledge.Record, 0, len(entries)),
		Stale:   []StaleEntry{},
		Edges:   []AdmittedEdge{},
	}

	for i, entry := range entries {
		link := entry.link
		version := VersionKey{Code: link.Control.Code, Version: link.Control.Version}
		_, controlSHA, controlPresent := controls.Lookup(link.Control)
		if !controlPresent {
			result.Records = append(result.Records, staleRecord(link, StaleControlAbsent))
			result.Stale = append(result.Stale, StaleEntry{
				ID:             link.ID,
				Reason:         StaleControlAbsent,
				Version:        version,
				VersionPresent: controls.HasVersion(version),
			})
			continue
		}

		facts := toTargetFacts(resolvedTargets[i])
		if lawReason := lawreview.CheckTargetDepends(link, facts); lawReason != "" {
			reason, err := parseStaleReason(lawReason)
			if err != nil {
				return Result{}, fmt.Errorf("%s: %w", link.ID, err)
			}
			result.Records = append(result.Records, staleRecord(link, reason))
			result.Stale = append(result.Stale, StaleEntry{
				ID:             link.ID,
				Reason:         reason,
				Version:        version,
				VersionPresent: true,
			})
			continue
		}

		if link.ControlSHA256 != controlSHA {
			result.Records = append(result.Records, staleRecord(link, StaleDependencyChanged))
			result.Stale = append(result.Stale, StaleEntry{
				ID:             link.ID,
				Reason:         StaleDependencyChanged,
				Version:        version,
				VersionPresent: true,
			})
			continue
		}

		if err := lawreview.CheckTargetQuote(link, facts.OwnText); err != nil {
			return Result{}, err
		}

		result.Records = append(result.Records, knowledge.Record{
			ID:        link.ID,
			Kind:      "control_law_link",
			TargetKey: link.TargetKey,
			Outcome:   knowledge.OutcomeApplied,
		})
		result.Edges = append(result.Edges, AdmittedEdge{
			EntryID:     link.ID,
			Control:     link.Control,
			LawCountry:  entry.country,
			DocumentKey: link.TargetKey,
			Anchor:      link.TargetAnchor,
			Relation:    link.RelationKind,
			Quote:       link.Quote,
		})
	}

	slices.SortFunc(result.Edges, compareEdges)
	return result, nil
}

func staleRecord(link knowledge.ControlLawLink, reason int) knowledge.Record {
	return knowledge.Record{
		ID:        link.ID,
		Kind:      "control_law_link",
		TargetKey: link.TargetKey,
		Outcome:   knowledge.OutcomeStale,
		Reason:    strconv.Itoa(reason),
	}
}

func parseStaleReason(reason string) (int, error) {
	switch reason {
	case "2":
		return StaleLawUnavailable, nil
	case "3":
		return StaleLawAmbiguous, nil
	case "4":
		return StaleDependencyChanged, nil
	default:
		return 0, fmt.Errorf("unexpected law stale reason %q", reason)
	}
}

func toTargetFacts(pt lawinput.ProjectedTarget) lawreview.TargetFacts {
	ancestors := make([]lawreview.ResolvedAnchor, len(pt.Ancestors))
	for i, a := range pt.Ancestors {
		ancestors[i] = lawreview.ResolvedAnchor{
			Anchor:    a.Anchor,
			Heading:   a.Heading,
			Ambiguous: a.Ambiguous,
		}
	}
	return lawreview.TargetFacts{
		DocumentPresent:  pt.Document.Present,
		TextComplete:     pt.Document.TextComplete,
		BaselineServed:   pt.Document.BaselineServed,
		NumberNorm:       pt.Document.NumberNorm,
		TextSource:       pt.Document.TextSource,
		TargetPresent:    pt.Present,
		Text:             pt.Text,
		Heading:          pt.Heading,
		Ancestors:        ancestors,
		AnchorAmbiguous:  pt.AnchorAmbiguous,
		OwnText:          pt.OwnText,
		OwnTextAmbiguous: pt.OwnTextAmbiguous,
	}
}

func compareScopedLinks(a, b scopedLink) int {
	if c := cmp.Compare(a.country, b.country); c != 0 {
		return c
	}
	if c := cmp.Compare(a.link.ID, b.link.ID); c != 0 {
		return c
	}
	if c := cmp.Compare(a.link.TargetKey, b.link.TargetKey); c != 0 {
		return c
	}
	return cmp.Compare(a.link.TargetAnchor, b.link.TargetAnchor)
}

func compareEdges(a, b AdmittedEdge) int {
	for _, c := range []int{
		cmp.Compare(a.Control.Code, b.Control.Code),
		cmp.Compare(a.Control.Version, b.Control.Version),
		cmp.Compare(a.Control.Citation, b.Control.Citation),
		cmp.Compare(a.LawCountry, b.LawCountry),
		cmp.Compare(a.DocumentKey, b.DocumentKey),
		cmp.Compare(a.Anchor, b.Anchor),
		cmp.Compare(a.Relation, b.Relation),
		cmp.Compare(a.EntryID, b.EntryID),
	} {
		if c != 0 {
			return c
		}
	}
	return 0
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

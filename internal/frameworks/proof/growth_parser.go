//go:build frameworksproof

package proof

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"
)

type growthCISPayload struct {
	Code     string               `json:"code"`
	Version  string               `json:"version"`
	Controls []growthCISNodeInput `json:"controls"`
}

type growthCISNodeInput struct {
	Citation       string `json:"citation"`
	Kind           string `json:"kind"`
	Parent         string `json:"parent"`
	PublisherTitle string `json:"publisher_title"`
	Body           string `json:"body"`
	Status         string `json:"status"`
}

func growthSourceFileName(ed GrowthEdition) string {
	if ed.CitationScheme == "cis-benchmark" {
		return ed.ID + ".pdf"
	}
	return ed.ID + ".json"
}

func GrowthParserTable(editions []GrowthEdition) (parse.Table, map[string][]byte, error) {
	defaults := parse.Default()
	table := defaults.Clone()
	files := make(map[string][]byte, len(editions))
	for _, ed := range editions {
		name := growthSourceFileName(ed)
		if _, dup := files[name]; dup {
			return nil, nil, fmt.Errorf("duplicate growth source file %q", name)
		}
		if ed.CitationScheme == "oscal-catalog" {
			raw, err := encodeOSCALCatalog(ed)
			if err != nil {
				return nil, nil, err
			}
			files[name] = raw
			continue
		}
		if ed.CitationScheme != "cis-benchmark" {
			return nil, nil, fmt.Errorf("unsupported citation scheme %q", ed.CitationScheme)
		}
		if _, exists := defaults[ed.ParserID]; exists {
			return nil, nil, fmt.Errorf("cannot override default parser %q", ed.ParserID)
		}
		if _, exists := table[ed.ParserID]; exists {
			return nil, nil, fmt.Errorf("duplicate custom parser %q", ed.ParserID)
		}
		raw, err := encodeCISSource(ed)
		if err != nil {
			return nil, nil, err
		}
		sourceSHA := fmt.Sprintf("%x", sha256.Sum256(raw))
		entry := parse.PDFParser{
			CitationScheme: "cis-benchmark",
			FirstEdition:   ed.FirstEdition,
			Revision:       ed.ParserRevision,
			Role:           "text",
			Format:         "pdf",
			Layout:         true,
			SourceSHA:      sourceSHA,
			EditionCode:    ed.Code,
			EditionVersion: ed.Version,
			Parse:          customCISParserFunc(sourceSHA),
		}
		if ed.Amends != "" {
			entry.AmendsCode = ed.Code
			entry.AmendsVersion = ed.Amends
		}
		table[ed.ParserID] = entry
		files[name] = raw
	}
	if err := table.Validate(); err != nil {
		return nil, nil, fmt.Errorf("validate growth parser table: %w", err)
	}
	return table, files, nil
}

func customCISParserFunc(expectedSHA string) func(parse.PDFInputs, string, *int) (*parse.Result, error) {
	return func(in parse.PDFInputs, sourceSHA string, expected *int) (*parse.Result, error) {
		if sourceSHA != expectedSHA {
			return nil, fmt.Errorf("source fingerprint mismatch")
		}
		if len(in.Layout) != 1 {
			return nil, fmt.Errorf("invalid synthetic CIS layout")
		}
		var payload growthCISPayload
		if err := json.Unmarshal([]byte(in.Layout[0]), &payload); err != nil {
			return nil, fmt.Errorf("decode synthetic CIS payload: %w", err)
		}
		nodes := make([]parse.Node, 0, len(payload.Controls))
		byCitation := make(map[string]int, len(payload.Controls))
		for i, c := range payload.Controls {
			parentIdx := -1
			if c.Parent != "" {
				idx, ok := byCitation[c.Parent]
				if !ok {
					return nil, fmt.Errorf("unknown synthetic CIS parent %q", c.Parent)
				}
				parentIdx = idx
			}
			norm := strings.ToUpper(strings.ReplaceAll(c.Citation, " ", ""))
			if !parse.ValidCISBenchmarkCitation(c.Citation) || norm != c.Citation {
				return nil, fmt.Errorf("invalid synthetic CIS citation %q", c.Citation)
			}
			nodes = append(nodes, parse.Node{
				Citation:       c.Citation,
				CitationNorm:   norm,
				Kind:           c.Kind,
				Parent:         parentIdx,
				Ordinal:        i,
				PublisherTitle: c.PublisherTitle,
				Body:           c.Body,
				Status:         c.Status,
			})
			byCitation[c.Citation] = i
		}
		result := &parse.Result{Nodes: nodes}
		if err := parse.ValidateCount(result, expected); err != nil {
			return nil, err
		}
		return result, nil
	}
}

func encodeCISSource(ed GrowthEdition) ([]byte, error) {
	payload := growthCISPayload{
		Code:     ed.Code,
		Version:  ed.Version,
		Controls: make([]growthCISNodeInput, 0, len(ed.Controls)),
	}
	for _, c := range ed.Controls {
		payload.Controls = append(payload.Controls, growthCISNodeInput{
			Citation:       c.Citation,
			Kind:           c.Kind,
			Parent:         c.Parent,
			PublisherTitle: c.PublisherTitle,
			Body:           c.Body,
			Status:         c.Status,
		})
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode synthetic CIS source %q: %w", ed.ID, err)
	}
	return raw, nil
}

type oscalPropWire struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type oscalPartWire struct {
	Prose string `json:"prose"`
}

type oscalControlWire struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Props    []oscalPropWire    `json:"props"`
	Parts    []oscalPartWire    `json:"parts,omitempty"`
	Controls []oscalControlWire `json:"controls,omitempty"`
}

type oscalGroupWire struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Props    []oscalPropWire    `json:"props"`
	Controls []oscalControlWire `json:"controls"`
}

func encodeOSCALCatalog(ed GrowthEdition) ([]byte, error) {
	groupIndex := map[string]int{}
	controlLoc := map[string][2]int{}
	var groups []oscalGroupWire
	for _, c := range ed.Controls {
		props := []oscalPropWire{{Name: "label", Value: c.Citation}}
		if c.Status == "withdrawn" {
			props = append(props, oscalPropWire{Name: "status", Value: "withdrawn"})
		}
		slug := strings.ToLower(c.Citation)
		switch c.Kind {
		case "family":
			groupIndex[c.Citation] = len(groups)
			groups = append(groups, oscalGroupWire{
				ID:    slug,
				Title: c.PublisherTitle,
				Props: props,
			})
		case "control":
			gIdx, ok := groupIndex[c.Parent]
			if !ok {
				return nil, fmt.Errorf("missing oscal family %q for %s", c.Parent, c.Citation)
			}
			item := oscalControlWire{ID: slug, Title: c.PublisherTitle, Props: props}
			if c.Body != "" {
				item.Parts = []oscalPartWire{{Prose: c.Body}}
			}
			cIdx := len(groups[gIdx].Controls)
			groups[gIdx].Controls = append(groups[gIdx].Controls, item)
			controlLoc[c.Citation] = [2]int{gIdx, cIdx}
		case "enhancement":
			loc, ok := controlLoc[c.Parent]
			if !ok {
				return nil, fmt.Errorf("missing oscal control %q for %s", c.Parent, c.Citation)
			}
			item := oscalControlWire{ID: slug, Title: c.PublisherTitle, Props: props}
			if c.Body != "" {
				item.Parts = []oscalPartWire{{Prose: c.Body}}
			}
			groups[loc[0]].Controls[loc[1]].Controls = append(groups[loc[0]].Controls[loc[1]].Controls, item)
		default:
			return nil, fmt.Errorf("unsupported oscal kind %q", c.Kind)
		}
	}
	doc := struct {
		Catalog struct {
			Metadata map[string]string `json:"metadata"`
			Groups   []oscalGroupWire  `json:"groups"`
		} `json:"catalog"`
	}{}
	doc.Catalog.Metadata = map[string]string{"id": ed.ID, "code": ed.Code, "version": ed.Version}
	doc.Catalog.Groups = groups
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode oscal catalog %q: %w", ed.ID, err)
	}
	return raw, nil
}

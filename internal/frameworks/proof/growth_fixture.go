//go:build frameworksproof

package proof

import (
	"embed"
	"io/fs"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

//go:embed testdata/growth.json
var embeddedGrowthFS embed.FS

const (
	embeddedGrowthFixtureName = "growth.json"
	GrowthEmbedderSynthetic   = "synthetic"
	GrowthEmbedderService     = "service"
)

type GrowthFixture struct {
	Version          int                      `json:"version"`
	Name             string                   `json:"name"`
	Embedder         string                   `json:"embedder"`
	Editions         []GrowthEdition          `json:"editions"`
	Base             []string                 `json:"base"`
	Orders           []GrowthOrder            `json:"orders"`
	CalibrationCases []GrowthCalibrationCase  `json:"calibration_cases"`
	Probes           []GrowthProbe            `json:"probes"`
	Expectations     []GrowthProbeExpectation `json:"expectations"`
}

type GrowthEdition struct {
	ID             string          `json:"id"`
	Code           string          `json:"code"`
	Version        string          `json:"version"`
	Amends         string          `json:"amends"`
	Name           string          `json:"name"`
	Publisher      string          `json:"publisher"`
	Language       string          `json:"language"`
	Access         string          `json:"access"`
	LicenseKind    string          `json:"license_kind"`
	LicenseURL     string          `json:"license_url"`
	Released       string          `json:"released"`
	Ordinal        int             `json:"ordinal"`
	Aliases        []string        `json:"aliases"`
	CitationScheme string          `json:"citation_scheme"`
	ParserID       string          `json:"parser_id"`
	ParserRevision string          `json:"parser_revision"`
	FirstEdition   bool            `json:"first_edition"`
	Controls       []GrowthControl `json:"controls"`
}

type GrowthControl struct {
	Citation       string         `json:"citation"`
	Kind           string         `json:"kind"`
	Parent         string         `json:"parent"`
	Title          string         `json:"title"`
	PublisherTitle string         `json:"publisher_title"`
	Body           string         `json:"body"`
	Status         string         `json:"status"`
	Vector         []VectorWeight `json:"vector"`
}

type VectorWeight struct {
	Dim    int     `json:"dim"`
	Weight float64 `json:"weight"`
}

type GrowthOrder struct {
	Name  string            `json:"name"`
	Steps []GrowthOrderStep `json:"steps"`
}

type GrowthOrderStep struct {
	Prefix string   `json:"prefix"`
	Add    []string `json:"add"`
}

type GrowthCalibrationCase struct {
	ID       string         `json:"id"`
	Question string         `json:"question"`
	Negative bool           `json:"negative"`
	Code     string         `json:"code"`
	Version  string         `json:"version"`
	Citation string         `json:"citation"`
	Vector   []VectorWeight `json:"vector"`
}

type GrowthProbe struct {
	ID       string              `json:"id"`
	Caller   string              `json:"caller"`
	Grants   []string            `json:"grants"`
	Question string              `json:"question"`
	Limit    int                 `json:"limit"`
	Filters  map[string][]string `json:"filters"`
	Prefixes []string            `json:"prefixes"`
	Modes    []string            `json:"modes"`
	Vector   []VectorWeight      `json:"vector"`
}

type GrowthTargetRank struct {
	Handle  string `json:"handle"`
	MaxRank int    `json:"max_rank"`
}

type GrowthProbeExpectation struct {
	ProbeID       string             `json:"probe_id"`
	Prefix        string             `json:"prefix"`
	Mode          string             `json:"mode"`
	ExpectedRoute string             `json:"expected_route"`
	Pins          []string           `json:"pins"`
	Targets       []GrowthTargetRank `json:"targets"`
	Decision      string             `json:"decision"`
}

type GrowthPrefix struct {
	Name     string
	Order    string
	Editions []GrowthEdition
}

func EmbeddedGrowthFS() fs.FS {
	sub, err := fs.Sub(embeddedGrowthFS, "testdata")
	if err != nil {
		panic(err)
	}
	return sub
}

func EmbeddedGrowthFixtures() map[string][]byte {
	data, err := embeddedGrowthFS.ReadFile("testdata/" + embeddedGrowthFixtureName)
	if err != nil {
		panic(err)
	}
	return map[string][]byte{embeddedGrowthFixtureName: append([]byte(nil), data...)}
}

func LoadEmbeddedGrowthFixture() (GrowthFixture, []byte, error) {
	raw := EmbeddedGrowthFixtures()[embeddedGrowthFixtureName]
	fixture, err := DecodeGrowthFixture(raw, GrowthEmbedderSynthetic)
	if err != nil {
		return GrowthFixture{}, nil, err
	}
	return fixture, raw, nil
}

func DecodePrivateFreeFixture(raw []byte) (GrowthFixture, error) {
	return DecodeGrowthFixture(raw, GrowthEmbedderService)
}

func (f GrowthFixture) Prefixes() []GrowthPrefix {
	byID := make(map[string]GrowthEdition, len(f.Editions))
	for _, ed := range f.Editions {
		byID[ed.ID] = ed
	}
	resolve := func(ids []string) []GrowthEdition {
		out := make([]GrowthEdition, 0, len(ids))
		for _, id := range ids {
			if ed, ok := byID[id]; ok {
				out = append(out, ed)
			}
		}
		return out
	}
	prefixes := []GrowthPrefix{{Name: "base", Editions: resolve(f.Base)}}
	for _, order := range f.Orders {
		ids := append([]string(nil), f.Base...)
		for _, step := range order.Steps {
			ids = append(ids, step.Add...)
			prefixes = append(prefixes, GrowthPrefix{
				Name:     step.Prefix,
				Order:    order.Name,
				Editions: resolve(ids),
			})
		}
	}
	return prefixes
}

func (f GrowthFixture) Prefix(name string) (GrowthPrefix, bool) {
	for _, p := range f.Prefixes() {
		if p.Name == name {
			return p, true
		}
	}
	return GrowthPrefix{}, false
}

func (f GrowthFixture) Expectation(probeID, prefix, mode string) (GrowthProbeExpectation, bool) {
	for _, exp := range f.Expectations {
		if exp.ProbeID == probeID && exp.Prefix == prefix && exp.Mode == mode {
			return exp, true
		}
	}
	return GrowthProbeExpectation{}, false
}

func (f GrowthFixture) ExpectedFamilies(prefix string) ([][2]string, error) {
	p, ok := f.Prefix(prefix)
	if !ok {
		return nil, errGrowthUnknownPrefix
	}
	byCode := map[string]string{}
	for _, ed := range p.Editions {
		family := steprecipe.RetrievalFamily(ed.Code, ed.CitationScheme == "cis-benchmark")
		if prior, exists := byCode[ed.Code]; exists && prior != family {
			return nil, errGrowthConflictingFamily
		}
		byCode[ed.Code] = family
	}
	codes := make([]string, 0, len(byCode))
	for code := range byCode {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	pairs := make([][2]string, 0, len(codes))
	for _, code := range codes {
		pairs = append(pairs, [2]string{code, byCode[code]})
	}
	return pairs, nil
}

func (f GrowthFixture) EqualPoolPairs() [][2]string {
	prefixes := f.Prefixes()
	sigs := make([]string, len(prefixes))
	for i, p := range prefixes {
		ids := make([]string, len(p.Editions))
		for j, ed := range p.Editions {
			ids[j] = ed.ID
		}
		slices.Sort(ids)
		sigs[i] = strings.Join(ids, "\x00")
	}
	var pairs [][2]string
	for i := range prefixes {
		for j := i + 1; j < len(prefixes); j++ {
			if sigs[i] == sigs[j] {
				pairs = append(pairs, [2]string{prefixes[i].Name, prefixes[j].Name})
			}
		}
	}
	return pairs
}

func (p GrowthProbe) CallerValue() serve.Caller {
	switch p.Caller {
	case "free-only":
		return serve.Caller{Readable: func(_ string, access string) bool { return access == "free" }}
	case "full":
		return serve.Caller{Readable: func(string, string) bool { return true }}
	case "mixed":
		allowed := make(map[string]bool, len(p.Grants))
		for _, code := range p.Grants {
			allowed[code] = true
		}
		return serve.Caller{Readable: func(code, access string) bool { return access == "free" || allowed[code] }}
	default:
		return serve.Caller{}
	}
}

func (p GrowthProbe) Request(mode string) serve.Request {
	req := serve.Request{Query: p.Question, Limit: p.Limit}
	if mode == "filtered" && len(p.Filters) > 0 {
		filters := make(map[string][]string, len(p.Filters))
		for k, v := range p.Filters {
			filters[k] = append([]string(nil), v...)
		}
		req.Filters = filters
	}
	return req
}

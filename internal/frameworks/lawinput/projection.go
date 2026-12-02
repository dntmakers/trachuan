package lawinput

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/lawkey"
	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/releasechanges"
)

const (
	ProjectionVersion  = 1
	MaxProjectionBytes = 16 << 20
)

type Target struct {
	DocumentKey string
	Anchor      string
}

type ProjectedAncestor struct {
	Anchor    string `json:"anchor"`
	Heading   string `json:"heading"`
	Ambiguous bool   `json:"ambiguous"`
}

type ProjectedDocument struct {
	Present          bool    `json:"present"`
	NumberNorm       string  `json:"number_norm"`
	TextSource       string  `json:"text_source"`
	TextComplete     bool    `json:"text_complete"`
	BaselineServed   bool    `json:"baseline_served"`
	StatusClass      string  `json:"status_class"`
	StatusBasis      string  `json:"status_basis"`
	IsCurrent        bool    `json:"is_current"`
	ValidityConflict bool    `json:"validity_conflict"`
	EffectiveFrom    *string `json:"eff_from"`
	EffectiveTo      *string `json:"eff_to"`
}

type ProjectedTarget struct {
	DocumentKey      string              `json:"document_key"`
	Anchor           string              `json:"anchor"`
	Document         ProjectedDocument   `json:"document"`
	Present          bool                `json:"present"`
	Text             string              `json:"text"`
	Heading          string              `json:"heading"`
	Ancestors        []ProjectedAncestor `json:"ancestors"`
	TargetAmbiguous  bool                `json:"target_ambiguous"`
	AnchorAmbiguous  bool                `json:"anchor_ambiguous"`
	OwnText          string              `json:"own_text"`
	OwnTextAmbiguous bool                `json:"own_text_ambiguous"`
}

func (t ProjectedTarget) AnyAnchorAmbiguous() bool {
	return t.AnchorAmbiguous
}

type Projection struct {
	Version int               `json:"version"`
	Targets []ProjectedTarget `json:"targets"`
}

var (
	validTextSources  = []string{"source_tree", "html_transcription", "pdf_text", "ocr", "none"}
	validStatusClass  = []string{"in_force", "partial", "expired", "not_yet", "suspended", "unknown"}
	validStatusBasis  = []string{"source_status", "derived_from_consolidated", "derived_from_text", "manual_correction"}
	currentStatusList = []string{"in_force", "partial"}
)

func MarshalProjection(p Projection) ([]byte, error) {
	if err := validateProjection(p); err != nil {
		return nil, err
	}
	normalized := Projection{
		Version: p.Version,
		Targets: make([]ProjectedTarget, len(p.Targets)),
	}
	for i, t := range p.Targets {
		if t.Ancestors == nil {
			t.Ancestors = []ProjectedAncestor{}
		}
		normalized.Targets[i] = t
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("encode law projection: %w", err)
	}
	canonical, err := releasechanges.CanonicalPayload(raw)
	if err != nil {
		return nil, fmt.Errorf("canonicalize law projection: %w", err)
	}
	if len(canonical) == 0 || len(canonical) > MaxProjectionBytes {
		return nil, errors.New("law projection exceeds size bound")
	}
	return []byte(canonical), nil
}

func ParseProjection(data []byte) (Projection, error) {
	if len(data) == 0 || len(data) > MaxProjectionBytes {
		return Projection{}, errors.New("invalid law projection size")
	}
	canonical, err := releasechanges.CanonicalPayload(data)
	if err != nil || !bytes.Equal([]byte(canonical), data) {
		return Projection{}, errors.New("noncanonical law projection")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Projection
	if err = dec.Decode(&p); err != nil {
		return Projection{}, errors.New("invalid law projection shape")
	}
	if _, err = dec.Token(); err != io.EOF {
		return Projection{}, errors.New("trailing data in law projection")
	}
	if p.Targets == nil {
		return Projection{}, errors.New("missing law projection targets")
	}
	for _, t := range p.Targets {
		if t.Ancestors == nil {
			return Projection{}, errors.New("missing law projection ancestors")
		}
	}
	reencoded, err := MarshalProjection(p)
	if err != nil {
		return Projection{}, err
	}
	if !bytes.Equal(reencoded, data) {
		return Projection{}, errors.New("noncanonical law projection")
	}
	return p, nil
}

func WriteProjection(w io.Writer, p Projection) error {
	if w == nil {
		return errors.New("projection writer is nil")
	}
	data, err := MarshalProjection(p)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func ReadProjection(r io.Reader) (Projection, error) {
	if r == nil {
		return Projection{}, errors.New("projection reader is nil")
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxProjectionBytes+1))
	if err != nil {
		return Projection{}, fmt.Errorf("read law projection: %w", err)
	}
	if len(data) == 0 || len(data) > MaxProjectionBytes {
		return Projection{}, errors.New("invalid law projection size")
	}
	return ParseProjection(data)
}

func validateProjection(p Projection) error {
	if p.Version != ProjectionVersion {
		return fmt.Errorf("unsupported law projection version %d", p.Version)
	}
	docs := make(map[string]ProjectedDocument, len(p.Targets))
	type docAnchorKey struct {
		documentKey, anchor string
	}
	levelAmbiguity := make(map[docAnchorKey]bool)
	for i, t := range p.Targets {
		if err := validateProjectedTarget(t); err != nil {
			return err
		}
		if i > 0 {
			prev := p.Targets[i-1]
			cmp := strings.Compare(prev.DocumentKey, t.DocumentKey)
			if cmp == 0 {
				cmp = strings.Compare(prev.Anchor, t.Anchor)
			}
			if cmp >= 0 {
				return errors.New("law projection targets must be strictly sorted by document key then anchor")
			}
		}
		if seen, ok := docs[t.DocumentKey]; ok {
			if !sameProjectedDocument(seen, t.Document) {
				return errors.New("inconsistent document facts in law projection")
			}
		} else {
			docs[t.DocumentKey] = t.Document
		}
		if t.Present {
			key := docAnchorKey{t.DocumentKey, t.Anchor}
			if prev, ok := levelAmbiguity[key]; ok && prev != t.TargetAmbiguous {
				return errors.New("inconsistent anchor ambiguity in law projection")
			}
			levelAmbiguity[key] = t.TargetAmbiguous
			for _, a := range t.Ancestors {
				ancKey := docAnchorKey{t.DocumentKey, a.Anchor}
				if prev, ok := levelAmbiguity[ancKey]; ok && prev != a.Ambiguous {
					return errors.New("inconsistent anchor ambiguity in law projection")
				}
				levelAmbiguity[ancKey] = a.Ambiguous
			}
		}
	}
	return nil
}

func validateProjectedTarget(t ProjectedTarget) error {
	if !lawkey.DocumentKey(t.DocumentKey) {
		return errors.New("invalid law projection document key")
	}
	if t.Anchor == "" || !utf8.ValidString(t.Anchor) || strings.ContainsRune(t.Anchor, 0) {
		return errors.New("invalid law projection anchor")
	}
	if err := validateProjectedDocument(t.Document); err != nil {
		return err
	}
	if !t.Document.Present && t.Present {
		return errors.New("present target in absent document")
	}
	if !t.Present {
		if t.Text != "" || t.Heading != "" || len(t.Ancestors) != 0 || t.TargetAmbiguous || t.AnchorAmbiguous || t.OwnText != "" || t.OwnTextAmbiguous {
			return errors.New("non-empty fields on absent law projection target")
		}
		return nil
	}
	if !utf8.ValidString(t.Text) || !utf8.ValidString(t.Heading) || !utf8.ValidString(t.OwnText) {
		return errors.New("invalid UTF-8 in law projection target")
	}
	if lawreview.AnchorHasSuffix(t.Anchor) && !t.TargetAmbiguous {
		return errors.New("suffixed target anchor must be marked ambiguous")
	}
	if err := validateAncestorChain(t.Ancestors, t.Anchor); err != nil {
		return err
	}
	anyAmbiguous := t.TargetAmbiguous
	for _, a := range t.Ancestors {
		if lawreview.AnchorHasSuffix(a.Anchor) && !a.Ambiguous {
			return errors.New("suffixed ancestor anchor must be marked ambiguous")
		}
		if a.Ambiguous {
			anyAmbiguous = true
		}
	}
	if t.AnchorAmbiguous != anyAmbiguous {
		return errors.New("contradictory anchor ambiguity flags in law projection")
	}
	return nil
}

func validateAncestorChain(ancestors []ProjectedAncestor, targetAnchor string) error {
	chain := make([]string, 0, len(ancestors)+1)
	seen := make(map[string]bool, len(ancestors)+1)
	for _, a := range ancestors {
		if a.Anchor == "" || !utf8.ValidString(a.Anchor) || strings.ContainsRune(a.Anchor, 0) || !utf8.ValidString(a.Heading) {
			return errors.New("invalid ancestor in law projection")
		}
		if seen[a.Anchor] {
			return errors.New("duplicate ancestor anchor in law projection")
		}
		seen[a.Anchor] = true
		chain = append(chain, a.Anchor)
	}
	if seen[targetAnchor] {
		return errors.New("duplicate anchor in law projection ancestry")
	}
	chain = append(chain, targetAnchor)
	maxRank := 0
	for i, cur := range chain {
		for j := i + 1; j < len(chain); j++ {
			if strings.HasPrefix(cur, chain[j]+"/") {
				return errors.New("out-of-order ancestor chain in law projection")
			}
		}
		if rank := anchorKindRank(cur); rank > 0 {
			if rank < maxRank {
				return errors.New("out-of-order ancestor chain in law projection")
			}
			maxRank = rank
		}
	}
	return nil
}

func anchorKindRank(anchor string) int {
	segment := anchor
	if i := strings.LastIndexByte(anchor, '/'); i >= 0 {
		segment = anchor[i+1:]
	}
	kind, _, ok := strings.Cut(segment, "-")
	if !ok {
		return 0
	}
	switch kind {
	case "phan":
		return 1
	case "chuong":
		return 2
	case "muc":
		return 3
	case "dieu":
		return 4
	case "khoan":
		return 5
	case "diem":
		return 6
	default:
		return 0
	}
}

func validateProjectedDocument(d ProjectedDocument) error {
	if !d.Present {
		if d.NumberNorm != "" || d.TextSource != "" || d.TextComplete || d.BaselineServed || d.StatusClass != "" || d.StatusBasis != "" || d.IsCurrent || d.ValidityConflict || d.EffectiveFrom != nil || d.EffectiveTo != nil {
			return errors.New("non-empty fields on absent law projection document")
		}
		return nil
	}
	if !utf8.ValidString(d.NumberNorm) || !slices.Contains(validTextSources, d.TextSource) {
		return errors.New("invalid law projection document metadata")
	}
	if d.TextSource == "none" && d.TextComplete {
		return errors.New("text_complete cannot be true when text_source is none")
	}
	if !slices.Contains(validStatusClass, d.StatusClass) || !slices.Contains(validStatusBasis, d.StatusBasis) {
		return errors.New("invalid law projection document status")
	}
	if d.IsCurrent != slices.Contains(currentStatusList, d.StatusClass) {
		return errors.New("inconsistent law projection document current flag")
	}
	if d.EffectiveFrom != nil && !validCivilDate(*d.EffectiveFrom) {
		return errors.New("invalid law projection eff_from date")
	}
	if d.EffectiveTo != nil && !validCivilDate(*d.EffectiveTo) {
		return errors.New("invalid law projection eff_to date")
	}
	if d.EffectiveFrom != nil && d.EffectiveTo != nil && *d.EffectiveTo < *d.EffectiveFrom {
		return errors.New("law projection eff_to precedes eff_from")
	}
	return nil
}

func validCivilDate(value string) bool {
	if len(value) != len(time.DateOnly) || strings.HasPrefix(value, "0000-") {
		return false
	}
	parsed, err := time.Parse(time.DateOnly, value)
	return err == nil && parsed.Format(time.DateOnly) == value
}

func sameProjectedDocument(a, b ProjectedDocument) bool {
	return a.Present == b.Present &&
		a.NumberNorm == b.NumberNorm &&
		a.TextSource == b.TextSource &&
		a.TextComplete == b.TextComplete &&
		a.BaselineServed == b.BaselineServed &&
		a.StatusClass == b.StatusClass &&
		a.StatusBasis == b.StatusBasis &&
		a.IsCurrent == b.IsCurrent &&
		a.ValidityConflict == b.ValidityConflict &&
		sameOptionalString(a.EffectiveFrom, b.EffectiveFrom) &&
		sameOptionalString(a.EffectiveTo, b.EffectiveTo)
}

func sameOptionalString(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

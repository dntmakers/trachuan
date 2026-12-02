package downstream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"danny.vn/trachuan/internal/releasechanges"
)

type wireVersionKey struct {
	Code    string `json:"code"`
	Version string `json:"version"`
}

type wireControlKey struct {
	Code     string `json:"code"`
	Version  string `json:"version"`
	Citation string `json:"citation"`
}

type wireLawKey struct {
	Country string `json:"country"`
	Key     string `json:"key"`
	Anchor  string `json:"anchor"`
}

type wireIdentityHeader struct {
	Kind     string            `json:"kind"`
	Version  int               `json:"version"`
	Rel      string            `json:"rel"`
	LawBasis map[string]string `json:"law_basis"`
}

type wireVersionRecord struct {
	Kind        string          `json:"kind"`
	ID          wireVersionKey  `json:"id"`
	Name        string          `json:"name"`
	Publisher   string          `json:"publisher"`
	Language    string          `json:"language"`
	Released    *string         `json:"released"`
	Ordinal     int             `json:"ordinal"`
	Access      string          `json:"access"`
	LicenceKind string          `json:"licence_kind"` //nolint:misspell // Wire format uses design field name.
	LicenceURL  *string         `json:"licence_url"`  //nolint:misspell // Wire format uses design field name.
	Supersedes  *wireVersionKey `json:"supersedes"`
	Amends      *wireVersionKey `json:"amends"`
}

type wireControlTitle struct {
	Value string `json:"value"`
	Terms string `json:"terms"`
}

type wireControlText struct {
	TitleOriginal string   `json:"title_original"`
	Body          string   `json:"body"`
	Notes         []string `json:"notes"`
	Tables        []string `json:"tables"`
}

type wireControlRecord struct {
	Kind        string           `json:"kind"`
	ID          wireControlKey   `json:"id"`
	ControlKind string           `json:"control_kind"`
	Parent      *wireControlKey  `json:"parent"`
	Ordinal     int              `json:"ordinal"`
	Status      string           `json:"status"`
	Title       wireControlTitle `json:"title"`
	Supersedes  *wireControlKey  `json:"supersedes"`
	Amends      *wireControlKey  `json:"amends"`
	Text        *wireControlText `json:"text,omitempty"`
}

type wireEdgeRecord struct {
	Kind     string         `json:"kind"`
	EdgeKind string         `json:"edge_kind"`
	From     wireControlKey `json:"from"`
	To       any            `json:"to"`
	Relation string         `json:"relation"`
	Source   string         `json:"source"`
	Resolved bool           `json:"resolved"`
	Evidence *string        `json:"evidence,omitempty"`
}

type wirePreviousRelease struct {
	Rel            string `json:"rel"`
	IdentitySHA256 string `json:"identity_sha256"`
}

type wireChangesHeader struct {
	Kind     string               `json:"kind"`
	Version  int                  `json:"version"`
	Rel      string               `json:"rel"`
	Previous *wirePreviousRelease `json:"previous"`
	Baseline bool                 `json:"baseline"`
}

type wireAccessChange struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

type wireVersionDelta struct {
	Kind string         `json:"kind"`
	ID   wireVersionKey `json:"id"`
}

type wireVersionChanged struct {
	Kind   string            `json:"kind"`
	ID     wireVersionKey    `json:"id"`
	Fields []string          `json:"fields"`
	Access *wireAccessChange `json:"access,omitempty"`
}

type wireControlDelta struct {
	Kind string         `json:"kind"`
	ID   wireControlKey `json:"id"`
}

type wireControlChanged struct {
	Kind   string         `json:"kind"`
	ID     wireControlKey `json:"id"`
	Fields []string       `json:"fields"`
}

type wireVersionLineage struct {
	Kind        string         `json:"kind"`
	Successor   wireVersionKey `json:"successor"`
	Predecessor wireVersionKey `json:"predecessor"`
	Change      string         `json:"change"`
}

type wireControlLineage struct {
	Kind        string         `json:"kind"`
	Successor   wireControlKey `json:"successor"`
	Predecessor wireControlKey `json:"predecessor"`
	Change      string         `json:"change"`
}

type wireEdgeDelta struct {
	Kind     string         `json:"kind"`
	EdgeKind string         `json:"edge_kind"`
	From     wireControlKey `json:"from"`
	To       any            `json:"to"`
	Relation string         `json:"relation"`
	Source   string         `json:"source"`
}

type wireEdgeChanged struct {
	Kind     string         `json:"kind"`
	EdgeKind string         `json:"edge_kind"`
	From     wireControlKey `json:"from"`
	To       any            `json:"to"`
	Relation string         `json:"relation"`
	Source   string         `json:"source"`
	Fields   []string       `json:"fields"`
}

func toWireVersionKey(k VersionKey) wireVersionKey {
	return wireVersionKey(k)
}

func toWireVersionKeyPtr(k *VersionKey) *wireVersionKey {
	if k == nil {
		return nil
	}
	w := toWireVersionKey(*k)
	return &w
}

func toWireControlKey(k ControlKey) wireControlKey {
	return wireControlKey(k)
}

func toWireControlKeyPtr(k *ControlKey) *wireControlKey {
	if k == nil {
		return nil
	}
	w := toWireControlKey(*k)
	return &w
}

func toWireEdgeTarget(t EdgeTarget) any {
	if t.Control != nil {
		return toWireControlKey(*t.Control)
	}
	return wireLawKey{Country: t.Law.Country, Key: t.Law.Key, Anchor: t.Law.Anchor}
}

func appendCanonicalLine(buf *bytes.Buffer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal record: %w", err)
	}
	canonical, err := releasechanges.CanonicalPayload(raw)
	if err != nil {
		return fmt.Errorf("canonicalize record: %w", err)
	}
	lineLen := len(canonical) + 1
	if lineLen > MaxLineBytes {
		return fmt.Errorf("line exceeds %d bytes", MaxLineBytes)
	}
	if buf.Len()+lineLen > MaxFileBytes {
		return fmt.Errorf("file exceeds %d bytes", MaxFileBytes)
	}
	buf.WriteString(canonical)
	buf.WriteByte('\n')
	return nil
}

func WriteIdentity(w io.Writer, id Identity) error {
	if err := ValidateIdentity(id); err != nil {
		return err
	}
	controls := slices.Clone(id.Controls)
	slices.SortFunc(controls, func(a, b ControlRecord) int { return compareControlKey(a.ID, b.ID) })
	edges := slices.Clone(id.Edges)
	slices.SortFunc(edges, compareEdgeRecord)
	versions := slices.Clone(id.Versions)
	slices.SortFunc(versions, func(a, b VersionRecord) int { return compareVersionKey(a.ID, b.ID) })

	lawBasis := id.Header.LawBasis
	if lawBasis == nil {
		lawBasis = map[string]string{}
	}
	var buf bytes.Buffer
	if err := appendCanonicalLine(&buf, wireIdentityHeader{
		Kind:     KindHeader,
		Version:  id.Header.Version,
		Rel:      id.Header.Rel,
		LawBasis: lawBasis,
	}); err != nil {
		return err
	}
	for _, c := range controls {
		var text *wireControlText
		if c.Text != nil {
			notes := c.Text.Notes
			if notes == nil {
				notes = []string{}
			}
			tables := c.Text.Tables
			if tables == nil {
				tables = []string{}
			}
			text = &wireControlText{
				TitleOriginal: c.Text.TitleOriginal,
				Body:          c.Text.Body,
				Notes:         notes,
				Tables:        tables,
			}
		}
		if err := appendCanonicalLine(&buf, wireControlRecord{
			Kind:        KindControl,
			ID:          toWireControlKey(c.ID),
			ControlKind: c.ControlKind,
			Parent:      toWireControlKeyPtr(c.Parent),
			Ordinal:     c.Ordinal,
			Status:      c.Status,
			Title:       wireControlTitle{Value: c.Title.Value, Terms: c.Title.Terms},
			Supersedes:  toWireControlKeyPtr(c.Supersedes),
			Amends:      toWireControlKeyPtr(c.Amends),
			Text:        text,
		}); err != nil {
			return err
		}
	}
	for _, e := range edges {
		if err := appendCanonicalLine(&buf, wireEdgeRecord{
			Kind:     KindEdge,
			EdgeKind: e.EdgeKind,
			From:     toWireControlKey(e.From),
			To:       toWireEdgeTarget(e.To),
			Relation: e.Relation,
			Source:   e.Source,
			Resolved: e.Resolved,
			Evidence: e.Evidence,
		}); err != nil {
			return err
		}
	}
	for _, v := range versions {
		if err := appendCanonicalLine(&buf, wireVersionRecord{
			Kind:        KindVersion,
			ID:          toWireVersionKey(v.ID),
			Name:        v.Name,
			Publisher:   v.Publisher,
			Language:    v.Language,
			Released:    v.Released,
			Ordinal:     v.Ordinal,
			Access:      v.Access,
			LicenceKind: v.LicenceKind,
			LicenceURL:  v.LicenceURL,
			Supersedes:  toWireVersionKeyPtr(v.Supersedes),
			Amends:      toWireVersionKeyPtr(v.Amends),
		}); err != nil {
			return err
		}
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("write identity: %w", err)
	}
	return nil
}

func wireChangeValue(r ChangeRecord) any {
	switch r.Kind {
	case ChangeVersionAdded, ChangeVersionRemoved:
		return wireVersionDelta{Kind: r.Kind, ID: toWireVersionKey(*r.VersionID)}
	case ChangeVersionChanged:
		var access *wireAccessChange
		if r.Access != nil {
			access = &wireAccessChange{Before: r.Access.Before, After: r.Access.After}
		}
		return wireVersionChanged{Kind: r.Kind, ID: toWireVersionKey(*r.VersionID), Fields: r.Fields, Access: access}
	case ChangeControlAdded, ChangeControlRemoved:
		return wireControlDelta{Kind: r.Kind, ID: toWireControlKey(*r.ControlID)}
	case ChangeControlChanged:
		return wireControlChanged{Kind: r.Kind, ID: toWireControlKey(*r.ControlID), Fields: r.Fields}
	case ChangeVersionSuperseded, ChangeVersionAmended:
		return wireVersionLineage{
			Kind:        r.Kind,
			Successor:   toWireVersionKey(*r.VersionSuccessor),
			Predecessor: toWireVersionKey(*r.VersionPredecessor),
			Change:      r.Change,
		}
	case ChangeControlSuperseded, ChangeControlAmended:
		return wireControlLineage{
			Kind:        r.Kind,
			Successor:   toWireControlKey(*r.ControlSuccessor),
			Predecessor: toWireControlKey(*r.ControlPredecessor),
			Change:      r.Change,
		}
	case ChangeEdgeAdded, ChangeEdgeRemoved:
		return wireEdgeDelta{
			Kind:     r.Kind,
			EdgeKind: r.EdgeKind,
			From:     toWireControlKey(*r.From),
			To:       toWireEdgeTarget(*r.To),
			Relation: r.Relation,
			Source:   r.Source,
		}
	default:
		return wireEdgeChanged{
			Kind:     r.Kind,
			EdgeKind: r.EdgeKind,
			From:     toWireControlKey(*r.From),
			To:       toWireEdgeTarget(*r.To),
			Relation: r.Relation,
			Source:   r.Source,
			Fields:   r.Fields,
		}
	}
}

func WriteChanges(w io.Writer, ch Changes) error {
	if err := ValidateChanges(ch); err != nil {
		return err
	}
	records := slices.Clone(ch.Records)
	slices.SortFunc(records, compareChangeRecord)

	var prev *wirePreviousRelease
	if ch.Header.Previous != nil {
		prev = &wirePreviousRelease{
			Rel:            ch.Header.Previous.Rel,
			IdentitySHA256: ch.Header.Previous.IdentitySHA256,
		}
	}
	var buf bytes.Buffer
	if err := appendCanonicalLine(&buf, wireChangesHeader{
		Kind:     KindHeader,
		Version:  ch.Header.Version,
		Rel:      ch.Header.Rel,
		Previous: prev,
		Baseline: ch.Header.Baseline,
	}); err != nil {
		return err
	}
	for _, r := range records {
		if err := appendCanonicalLine(&buf, wireChangeValue(r)); err != nil {
			return err
		}
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("write changes: %w", err)
	}
	return nil
}

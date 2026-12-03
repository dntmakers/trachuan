package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/knowledge"
)

const knowledgeReportOutput = "knowledge-report.json"

var errFrozenDirectSourceMissing = errors.New("frozen direct source missing")

type frozenSourceReader struct {
	frozen *snapshotParseInputs
}

func (r frozenSourceReader) ReadSource(_ registry.Framework, file registry.File) ([]byte, error) {
	name := "files/" + file.Path
	if _, exists := r.frozen.outputs[name]; !exists {
		return nil, errFrozenDirectSourceMissing
	}
	data, err := r.frozen.read(name, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errFrozenDirectSourceMissing
	}
	return data, err
}

type wireTypedEvidenceV3 struct {
	Value      string   `json:"value"`
	Requires   []string `json:"requires"`
	TextSource *string  `json:"text_source"`
}

type wireTypedEdgeV3 struct {
	Kind      string               `json:"kind"`
	From      relate.Key           `json:"from"`
	To        any                  `json:"to"`
	Relation  string               `json:"relation"`
	Source    string               `json:"source"`
	Resolved  bool                 `json:"resolved"`
	Admission string               `json:"admission"`
	Evidence  *wireTypedEvidenceV3 `json:"evidence,omitempty"`
}

type derivedRelate struct {
	edges       []relate.TypedEdge
	gaps        []Gap
	records     []knowledge.Record
	edgesBytes  []byte
	gapsBytes   []byte
	reportBytes []byte
}

func deriveRelate(ctx context.Context, frozen *snapshotParseInputs, base string) (derivedRelate, error) {
	if err := ctx.Err(); err != nil {
		return derivedRelate{}, err
	}
	reg := frozen.registry
	catalogRows, err := readStepRows[catalog](frozen, base, "parse", "catalogs.jsonl")
	if err != nil {
		return derivedRelate{}, err
	}
	catalogs := make(map[string]*parse.Result, len(catalogRows))
	for _, row := range catalogRows {
		catalogs[row.Code+":"+row.Version] = &parse.Result{Nodes: row.Nodes}
	}

	_, controls, lawRes, err := checkFrozenLawLinks(frozen, base)
	if err != nil {
		return derivedRelate{}, err
	}
	if err = ctx.Err(); err != nil {
		return derivedRelate{}, err
	}

	releaseControls := make(map[relate.Key]bool, len(controls))
	for _, c := range controls {
		releaseControls[relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}] = true
	}

	lawLinks := make([]relate.LawLink, 0, len(lawRes.Edges))
	lawQuotes := make(map[string]string, len(lawRes.Edges))
	for _, edge := range lawRes.Edges {
		from := relate.Key{Code: edge.Control.Code, Version: edge.Control.Version, Citation: edge.Control.Citation}
		to := relate.LawKey{Country: edge.LawCountry, Key: edge.DocumentKey, Anchor: edge.Anchor}
		lawLinks = append(lawLinks, relate.LawLink{From: from, To: to})
		pub := relate.PublicKey{From: from, Law: &to, Relation: edge.Relation, Source: "reviewed-knowledge"}
		lawQuotes[publicKeyID(pub)] = edge.Quote
	}

	reviewedBytes, err := frozen.read(mappingEdgesInput, true)
	if err != nil {
		return derivedRelate{}, err
	}
	admitted, err := relate.Admit(reg, catalogs, frozenSourceReader{frozen: frozen}, reviewedBytes, lawLinks)
	if err != nil {
		if errors.Is(err, relate.ErrReviewedKeyForDirectSource) {
			return derivedRelate{}, relate.ErrReviewedKeyForDirectSource
		}
		if errors.Is(err, errFrozenDirectSourceMissing) {
			return derivedRelate{}, errFrozenDirectSourceMissing
		}
		return derivedRelate{}, hide("admit relate edges", err)
	}

	evidenceByKey := make(map[string]string, len(admitted.Evidence))
	for _, candidate := range admitted.Evidence {
		evidenceByKey[publicKeyID(candidate.Key)] = candidate.Value
	}

	versions := releaseVersions(reg)
	releaseAccess := make(map[string]string, len(versions))
	for _, v := range versions {
		releaseAccess[versionKey(v.Code, v.Version)] = v.Access
	}

	edges := make([]relate.TypedEdge, 0, len(admitted.Keys))
	var rawGaps []Gap
	for _, item := range admitted.Keys {
		kind := item.Key.Kind()
		if kind == "control_law" {
			quote, ok := lawQuotes[publicKeyID(item.Key)]
			if !ok || quote == "" {
				return derivedRelate{}, fmt.Errorf("missing verified law quote")
			}
			law := *item.Key.Law
			edges = append(edges, relate.TypedEdge{
				Kind:      kind,
				From:      item.Key.From,
				Law:       &law,
				Relation:  item.Key.Relation,
				Source:    item.Key.Source,
				Resolved:  true,
				Admission: item.Basis,
				Evidence: &relate.TypedEvidence{
					Value:         quote,
					Requires:      []string{},
					TextSource:    nil,
					HasTextSource: true,
				},
			})
			continue
		}
		to := *item.Key.Control
		resolved := releaseControls[item.Key.From] && releaseControls[to]
		edge := relate.TypedEdge{
			Kind:      kind,
			From:      item.Key.From,
			Control:   &to,
			Relation:  item.Key.Relation,
			Source:    item.Key.Source,
			Resolved:  resolved,
			Admission: item.Basis,
		}
		if !resolved {
			citation := item.Key.From.Citation
			rawGaps = append(rawGaps, Gap{
				Kind:     "mapping_unresolved",
				Code:     item.Key.From.Code,
				Version:  item.Key.From.Version,
				Citation: &citation,
				Count:    1,
			})
		}
		if value, ok := evidenceByKey[publicKeyID(item.Key)]; ok && value != "" {
			if requires, verifiable := controlEvidenceRequires(versions, releaseAccess, edge); verifiable {
				edge.Evidence = &relate.TypedEvidence{
					Value:         value,
					Requires:      requires,
					TextSource:    nil,
					HasTextSource: true,
				}
			}
		}
		edges = append(edges, edge)
	}

	for vk, count := range admitted.MappingDropped {
		if count > 0 {
			rawGaps = append(rawGaps, Gap{
				Kind:    "mapping_dropped",
				Code:    vk.Code,
				Version: vk.Version,
				Count:   count,
			})
		}
	}
	for _, stale := range lawRes.Stale {
		if !stale.VersionPresent {
			continue
		}
		entryID := stale.ID
		rawGaps = append(rawGaps, Gap{
			Kind:     "knowledge_stale",
			Code:     stale.Version.Code,
			Version:  stale.Version.Version,
			Citation: &entryID,
			Count:    1,
			Detail:   fmt.Sprintf("1:%d", stale.Reason),
		})
	}

	gaps := aggregateRelateGaps(rawGaps)
	if err = validateAndSortGaps(gaps); err != nil {
		return derivedRelate{}, err
	}
	records := lawRes.Records
	if records == nil {
		records = []knowledge.Record{}
	}

	edgesBytes, err := encodeTypedEdgesV3(edges)
	if err != nil {
		return derivedRelate{}, err
	}
	gapsBytes, err := encodeRowsBytes(gaps)
	if err != nil {
		return derivedRelate{}, err
	}
	reportBytes, err := json.Marshal(records)
	if err != nil {
		return derivedRelate{}, hide("encode knowledge report", err)
	}
	reportBytes = append(reportBytes, '\n')

	return derivedRelate{
		edges:       edges,
		gaps:        gaps,
		records:     records,
		edgesBytes:  edgesBytes,
		gapsBytes:   gapsBytes,
		reportBytes: reportBytes,
	}, nil
}

func controlEvidenceRequires(versions []registry.Framework, releaseAccess map[string]string, edge relate.TypedEdge) ([]string, bool) {
	if edge.Admission == "reviewed_key" || edge.Control == nil {
		return nil, false
	}
	sourceKeys, err := evidenceSourceVersions(versions, edge)
	if err != nil {
		return nil, false
	}
	keys := make([]string, 0, 2+len(sourceKeys))
	keys = append(keys, versionKey(edge.From.Code, edge.From.Version), versionKey(edge.Control.Code, edge.Control.Version))
	keys = append(keys, sourceKeys...)
	sort.Strings(keys)
	keys = slices.Compact(keys)

	requires := []string{}
	for _, key := range keys {
		access, ok := releaseAccess[key]
		if !ok || (access != "free" && access != "licensed") {
			return nil, false
		}
		if access == "licensed" {
			requires = append(requires, "fw:"+key)
		}
	}
	sort.Strings(requires)
	requires = slices.Compact(requires)
	return requires, true
}

func encodeTypedEdgesV3(edges []relate.TypedEdge) ([]byte, error) {
	rows := make([]wireTypedEdgeV3, len(edges))
	for i, edge := range edges {
		var to any
		if edge.Control != nil {
			to = *edge.Control
		} else if edge.Law != nil {
			to = *edge.Law
		} else {
			return nil, fmt.Errorf("edge kind endpoint mismatch")
		}
		var ev *wireTypedEvidenceV3
		if edge.Evidence != nil {
			reqs := edge.Evidence.Requires
			if reqs == nil {
				reqs = []string{}
			}
			ev = &wireTypedEvidenceV3{
				Value:      edge.Evidence.Value,
				Requires:   reqs,
				TextSource: edge.Evidence.TextSource,
			}
		}
		rows[i] = wireTypedEdgeV3{
			Kind:      edge.Kind,
			From:      edge.From,
			To:        to,
			Relation:  edge.Relation,
			Source:    edge.Source,
			Resolved:  edge.Resolved,
			Admission: edge.Admission,
			Evidence:  ev,
		}
	}
	return encodeRowsBytes(rows)
}

func encodeRowsBytes[T any](rows []T) ([]byte, error) {
	var data []byte
	for _, row := range rows {
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, hide("encode row", err)
		}
		data = append(data, encoded...)
		data = append(data, '\n')
	}
	return data, nil
}

func publicKeyID(k relate.PublicKey) string {
	var target [4]string
	if k.Control != nil {
		target = [4]string{"control", k.Control.Code, k.Control.Version, k.Control.Citation}
	} else if k.Law != nil {
		target = [4]string{"law_provision", k.Law.Country, k.Law.Key, k.Law.Anchor}
	}
	b, _ := json.Marshal([]string{k.From.Code, k.From.Version, k.From.Citation, target[0], target[1], target[2], target[3], k.Relation, k.Source})
	return string(b)
}

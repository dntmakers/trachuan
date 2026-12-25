//go:build frameworksproof

package build

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"sort"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func parseProofControls(ctx context.Context, frozen *snapshotParseInputs, extractor PDFExtractor) ([]Control, error) {
	reg := frozen.registry
	table := reg.ParserTable
	titles := map[relate.Key]string{}
	if frozen.titles != nil {
		var err error
		titles, err = parseTitles(frozen.titles)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
	}
	var decisions map[OCREditionKey]OCRGateDecision
	selection := steprecipe.OCRSelection(frozen.manifest.Recipe.Version)
	if selection != 0 {
		if frozen.ocr == nil {
			return nil, proofFailure("freeze", fmt.Errorf("OCR gate unavailable"))
		}
		var err error
		decisions, err = frozen.ocr.Gate(frozen.dir, reg, frozen.manifest.Outputs, frozen.waivers, frozen.approvals, selection)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
	}
	versions := releaseVersions(reg)
	if _, err := orderedVersions(versions); err != nil {
		return nil, proofFailure("freeze", err)
	}
	var catalogs []catalog
	titleCatalog := newTitleCatalog()
	for _, v := range versions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := v.SelectedSourceWithTable(table)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
		data, ok := frozen.sources[file.Path]
		if !ok {
			return nil, proofFailure("freeze", fmt.Errorf("snapshot source missing"))
		}
		var pages []string
		entry, _ := table.Requirements(v.Parser)
		if entry.OCRPages && selection != 0 {
			decision, exists := decisions[OCREditionKey{Code: v.Code, Version: v.Version}]
			if !exists {
				return nil, proofFailure("freeze", fmt.Errorf("OCR gate decision missing"))
			}
			if !decision.Admitted {
				titleCatalog.blocked[OCREditionKey{Code: v.Code, Version: v.Version}] = true
				catalogs = append(catalogs, catalog{v.Code, v.Version, "", []parse.Node{}})
				continue
			}
			pages = decision.Pages
		}
		result, err := parseSourceWithOCR(ctx, v, data, extractor, table, pages)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
		if err = validateLineage(result.Nodes); err != nil {
			return nil, proofFailure("freeze", err)
		}
		catalogs = append(catalogs, catalog{v.Code, v.Version, "", result.Nodes})
		titleCatalog.add(v, result.Nodes)
	}
	if _, err := titleCatalog.validate(titles, false); err != nil {
		return nil, proofFailure("freeze", err)
	}
	var controls []Control
	for i, v := range versions {
		var rows []Control
		for _, n := range catalogs[i].Nodes {
			row := Control{Code: v.Code, Version: v.Version, Citation: n.Citation, CitationNorm: n.CitationNorm, Kind: n.Kind, Ordinal: n.Ordinal, Status: n.Status}
			if n.Kind == "amendment" {
				citation := n.Citation
				row.Amends = &citation
			}
			rows = append(rows, row)
		}
		sort.Slice(rows, func(a, b int) bool { return rows[a].CitationNorm < rows[b].CitationNorm })
		controls = append(controls, rows...)
	}
	if err := validateAmendments(versions, controls, table); err != nil {
		return nil, proofFailure("freeze", err)
	}
	return controls, nil
}

func checkProofSnapshotInputs(frozen *snapshotParseInputs) ([]byte, error) {
	for _, name := range []string{"trachuan/golden.csv", "trachuan/golden-review.yaml", "sources/frameworks-floors.yaml", "trachuan/floors.yaml"} {
		if _, ok := frozen.outputs[name]; !ok {
			return nil, proofFailure("freeze", fmt.Errorf("snapshot missing required %s", name))
		}
	}
	golden, err := frozen.read("trachuan/golden.csv", false)
	if err != nil {
		return nil, proofSnapshotFailure(err)
	}
	if _, err = goldenColumns(csv.NewReader(bytes.NewReader(golden))); err != nil {
		return nil, proofFailure("freeze", err)
	}
	if _, err = frozen.read("trachuan/golden-review.yaml", false); err != nil {
		return nil, proofSnapshotFailure(err)
	}
	for _, name := range []string{"sources/frameworks-floors.yaml", "trachuan/floors.yaml"} {
		raw, readErr := frozen.read(name, false)
		if readErr != nil {
			return nil, proofSnapshotFailure(readErr)
		}
		if _, parseErr := parseFloors(raw); parseErr != nil {
			return nil, proofFailure("freeze", parseErr)
		}
	}
	return golden, nil
}

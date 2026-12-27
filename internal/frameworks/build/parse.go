package build

import (
	"context"
	"fmt"
	"sort"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type catalog struct {
	Code       string       `json:"code"`
	Version    string       `json:"version"`
	TextSource string       `json:"text_source,omitempty"`
	Nodes      []parse.Node `json:"nodes"`
}

func parseStep(ctx context.Context, base, dir string, table parse.Table) error {
	frozen, err := readSnapshotParseInputs(base, table)
	if err != nil {
		return err
	}
	if err = frozen.loadParseInputs(); err != nil {
		return err
	}
	return parseStepWith(ctx, base, dir, nil, frozen)
}

func parseStepWith(ctx context.Context, base, dir string, extractor PDFExtractor, frozen *snapshotParseInputs) error {
	if frozen == nil || frozen.registry == nil {
		return fmt.Errorf("snapshot inputs missing")
	}
	reg := frozen.registry
	table := reg.ParserTable
	titles := map[relate.Key]string{}
	if frozen.titles != nil {
		var err error
		titles, err = parseTitles(frozen.titles)
		if err != nil {
			return err
		}
	}
	var controls []Control
	var catalogs []catalog
	var gaps []Gap
	var decisions map[OCREditionKey]OCRGateDecision
	selection := steprecipe.OCRSelection(frozen.manifest.Recipe.Version)
	if selection != 0 {
		if frozen.ocr == nil {
			return fmt.Errorf("OCR gate unavailable")
		}
		var err error
		decisions, err = frozen.ocr.Gate(frozen.dir, reg, frozen.manifest.Outputs, frozen.waivers, frozen.approvals, selection)
		if err != nil {
			return fmt.Errorf("OCR gate: %w", err)
		}
	}
	versions := releaseVersions(reg)
	if _, err := orderedVersions(versions); err != nil {
		return err
	}
	titleCatalog := newTitleCatalog()
	for _, v := range versions {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		file, selectErr := v.SelectedSourceWithTable(table)
		if selectErr != nil {
			return hide("select source", selectErr)
		}
		data, ok := frozen.sources[file.Path]
		if !ok {
			return fmt.Errorf("snapshot source missing")
		}
		var pages []string
		entry, _ := table.Requirements(v.Parser)
		var decision OCRGateDecision
		if entry.OCRPages && selection != 0 {
			var exists bool
			decision, exists = decisions[OCREditionKey{Code: v.Code, Version: v.Version}]
			if !exists {
				return fmt.Errorf("OCR gate decision missing")
			}
		}
		textSource := ""
		if selection == 2 {
			textSource = catalogTextSource(file, entry.OCRPages, decision)
		}
		if entry.OCRPages && selection != 0 {
			if !decision.Admitted {
				titleCatalog.blocked[OCREditionKey{Code: v.Code, Version: v.Version}] = true
				gaps = append(gaps, Gap{Kind: "ocr_blocked", Code: v.Code, Version: v.Version, Count: 1})
				catalogs = append(catalogs, catalog{v.Code, v.Version, textSource, []parse.Node{}})
				continue
			}
			if decision.Flagged {
				gaps = append(gaps, Gap{Kind: "ocr_flagged", Code: v.Code, Version: v.Version, Count: 1})
			}
			pages = decision.Pages
		}
		result, parseErr := parseSourceWithOCR(ctx, v, data, extractor, table, pages)
		if parseErr != nil {
			return parseErr
		}
		if lineageErr := validateLineage(result.Nodes); lineageErr != nil {
			return lineageErr
		}
		catalogs = append(catalogs, catalog{v.Code, v.Version, textSource, result.Nodes})
		titleCatalog.add(v, result.Nodes)
	}
	titles, err := titleCatalog.validate(titles, false)
	if err != nil {
		return err
	}
	for i, v := range versions {
		result := &parse.Result{Nodes: catalogs[i].Nodes}
		var rows []Control
		for _, n := range result.Nodes {
			row := Control{Code: v.Code, Version: v.Version, Citation: n.Citation, CitationNorm: n.CitationNorm, Kind: n.Kind, Ordinal: n.Ordinal, Status: n.Status, TitleOriginal: n.PublisherTitle, Body: n.Body, BodyBlocks: n.BodyBlocks, Notes: []string{}, Tables: []string{}}
			if n.Kind == "amendment" {
				citation := n.Citation
				row.Amends = &citation
			}
			if n.Parent >= 0 {
				parent := result.Nodes[n.Parent].Citation
				row.Parent = &parent
			}
			key := relate.Key{Code: v.Code, Version: v.Version, Citation: n.Citation}
			title, present := titles[key]
			if !present && v.Access == "free" {
				title = n.PublisherTitle
			}
			if title != "" {
				row.Title = &title
			} else if v.Access == "licensed" {
				citation := n.Citation
				gaps = append(gaps, Gap{Kind: "title_missing", Code: v.Code, Version: v.Version, Citation: &citation, Count: 1})
			}
			rows = append(rows, row)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].CitationNorm < rows[j].CitationNorm })
		controls = append(controls, rows...)
	}
	if err := validateAmendments(versions, controls, table); err != nil {
		return err
	}
	version := frozen.parseVersion
	if version == 0 {
		version = parseVersionFor(recipePair{}, frozen.manifest.Recipe.Version)
	}
	if err := writeControls(dir, version, controls, frozen.stage); err != nil {
		return err
	}
	if err := writeRows(dir, "catalogs.jsonl", catalogs, frozen.stage); err != nil {
		return err
	}
	return writeGaps(dir, gaps, frozen.stage)
}

func validateLineage(nodes []parse.Node) error {
	ordinals := map[int]bool{}
	for i, n := range nodes {
		if n.Ordinal < 0 || ordinals[n.Ordinal] {
			return fmt.Errorf("invalid control ordinal")
		}
		ordinals[n.Ordinal] = true
		seen := map[int]bool{i: true}
		for parent := n.Parent; parent != -1; parent = nodes[parent].Parent {
			if parent < 0 || parent >= len(nodes) || seen[parent] {
				return fmt.Errorf("invalid control lineage")
			}
			seen[parent] = true
		}
	}
	return nil
}

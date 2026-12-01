package build

import (
	"context"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/relate"
)

func readRelateRows(frozen *snapshotParseInputs, base string) ([]relate.Edge, error) {
	step, err := frozen.artifactState().capture(base, "relate")
	if err != nil {
		return nil, err
	}
	switch step.manifest.Recipe.Version {
	case 4:
		if step.manifest.Recipe.Name == "relate" && step.manifest.Recipe.Parameters["schema"] == "edges/1" {
			return readStepRows[relate.Edge](frozen, base, "relate", "edges.jsonl")
		}
	}
	return nil, fmt.Errorf("unsupported relate recipe")
}

func relateStep(ctx context.Context, base, dir string, snapshots ...*snapshotParseInputs) error {
	frozen, err := snapshotForStep(base, snapshots...)
	if err != nil {
		return err
	}
	reg := frozen.registry
	rows, err := readStepRows[catalog](frozen, base, "parse", "catalogs.jsonl")
	if err != nil {
		return err
	}
	catalogs := map[string]*parse.Result{}
	for _, row := range rows {
		catalogs[row.Code+":"+row.Version] = &parse.Result{Nodes: row.Nodes}
	}
	var inputs []relate.Input
	var gaps []Gap
	for _, v := range releaseVersions(reg) {
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		nodes := catalogs[v.Code+":"+v.Version].Nodes
		dropped := 0
		for _, file := range v.Files {
			if file.Role != "mapping workbook" {
				continue
			}
			data, readErr := frozen.read("files/"+file.Path, false)
			if readErr != nil {
				return readErr
			}
			mappings, count, workbookErr := relate.Workbook(file.Parser, data, nodes)
			if workbookErr != nil {
				return hide("parse mapping workbook", workbookErr)
			}
			inputs = append(inputs, mappings...)
			dropped += count
		}
		if dropped > 0 {
			gaps = append(gaps, Gap{Kind: "mapping_dropped", Code: v.Code, Version: v.Version, Count: dropped})
		}
	}
	edges, stats, err := relate.Build(reg, catalogs, inputs)
	if err != nil {
		return hide("build edges", err)
	}
	for key, count := range stats.DroppedByVersion {
		gaps = append(gaps, Gap{Kind: "mapping_dropped", Code: key.Code, Version: key.Version, Count: count})
	}
	edges, gaps = releaseMappings(edges, gaps)
	if err := writeRows(dir, "edges.jsonl", edges, frozen.stage); err != nil {
		return err
	}
	return writeGaps(dir, gaps, frozen.stage)
}

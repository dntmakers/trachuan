package build

import (
	"context"
	"path/filepath"
)

func relateStep(ctx context.Context, base, dir string, snapshots ...*snapshotParseInputs) error {
	frozen, err := snapshotForStep(base, snapshots...)
	if err != nil {
		return err
	}
	derived, err := deriveRelate(ctx, frozen, base)
	if err != nil {
		return err
	}
	if err = writeFile(dir, "edges.jsonl", derived.edgesBytes, frozen.stage); err != nil {
		return err
	}
	if err = writeFile(dir, "gaps.jsonl", derived.gapsBytes, frozen.stage); err != nil {
		return err
	}
	if err = writeFile(dir, knowledgeReportOutput, derived.reportBytes, frozen.stage); err != nil {
		return err
	}
	edgesRaw, err := readFile(filepath.Join(dir, "edges.jsonl"))
	if err != nil {
		return err
	}
	gapsRaw, err := readFile(filepath.Join(dir, "gaps.jsonl"))
	if err != nil {
		return err
	}
	reportRaw, err := readFile(filepath.Join(dir, knowledgeReportOutput))
	if err != nil {
		return err
	}
	return verifyRelateBytes(ctx, frozen, base, 6, edgesRaw, gapsRaw, reportRaw)
}

package build

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/knowledge"
)

var ErrLinksStale = errors.New("stale control-law links")

type CheckLinksLawRelease struct {
	Country         string `json:"country"`
	Rel             string `json:"rel"`
	Sequence        int64  `json:"sequence"`
	ManifestSHA256  string `json:"manifest_sha256"`
	DumpSHA256      string `json:"dump_sha256"`
	KnowledgeSHA256 string `json:"knowledge_sha256"`
}

type CheckLinksReport struct {
	LawReleases []CheckLinksLawRelease `json:"law_releases"`
	Records     []knowledge.Record     `json:"records"`
}

func CheckLinks(ctx context.Context, out io.Writer, options RunOptions) error {
	if out == nil {
		return fmt.Errorf("output writer is required")
	}
	return stageLinkReview(ctx, "check-links", options, func(frozen *snapshotParseInputs, base string) error {
		reportReleases, _, res, checkErr := checkFrozenLawLinks(frozen, base)
		if checkErr != nil {
			return checkErr
		}
		return writeCheckLinksOutcome(out, reportReleases, res, nil)
	})
}

func stageLinkReview(ctx context.Context, prefix string, options RunOptions, fn func(*snapshotParseInputs, string) error) (err error) {
	options.ParserTable = options.ParserTable.Clone()
	if err = options.ParserTable.Validate(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	cfg, err := resolveRunConfig(options.Config)
	if err != nil {
		return err
	}
	cfg, err = prepareConfig(cfg)
	if err != nil {
		return err
	}
	options.Config = cfg
	work := cfg.WorkDir
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return hide("create run id", err)
	}
	runID := fmt.Sprintf("%x", id)
	base, err := checkedDir(filepath.Join(work, prefix+"-"+runID))
	if err != nil {
		return err
	}
	if !contained(base, work) {
		return unsafePathError{fmt.Errorf("scratch directory outside work directory")}
	}
	if err = os.Mkdir(base, 0700); err != nil {
		return hide("create scratch directory", err)
	}
	removeScratch := options.removeScratch
	if removeScratch == nil {
		removeScratch = removeTemp
	}
	defer func() {
		if removeErr := removeScratch(base); removeErr != nil && err == nil {
			err = removeErr
		}
	}()

	options.state = &runState{}
	options.validateReleaseRecipe = true
	options.skipPredecessor = true
	request := DatabaseRequest{WorkDir: work, RunID: runID}
	for _, step := range []string{"snapshot", "parse"} {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("%s: %w", step, ctxErr)
		}
		if stepErr := runStep(ctx, base, step, request, cfg.SourceDir, io.Discard, nil, nil, options); stepErr != nil {
			return fmt.Errorf("%s: %w", step, stepErr)
		}
	}

	if len(options.state.snapshotManifest) == 0 {
		return fmt.Errorf("snapshot manifest missing")
	}
	frozen, err := readSnapshotWithManifest(base, options.ParserTable, options.state.snapshotManifest)
	if err != nil {
		return err
	}
	frozen.state = options.state
	return fn(frozen, base)
}

func writeCheckLinksOutcome(out io.Writer, releases []CheckLinksLawRelease, res linkcheck.Result, checkErr error) error {
	if checkErr != nil {
		return hide("validate control-law links", checkErr)
	}
	if releases == nil {
		releases = []CheckLinksLawRelease{}
	}
	records := res.Records
	if records == nil {
		records = []knowledge.Record{}
	}
	report := CheckLinksReport{
		LawReleases: releases,
		Records:     records,
	}
	if err := writeCheckLinksReport(out, report); err != nil {
		return err
	}
	if len(res.Stale) > 0 {
		return ErrLinksStale
	}
	return nil
}

func writeCheckLinksReport(out io.Writer, report CheckLinksReport) error {
	encoded, err := json.Marshal(report)
	if err != nil {
		return hide("encode link check report", err)
	}
	encoded = append(encoded, '\n')
	if _, err := out.Write(encoded); err != nil {
		return hide("write link check report", err)
	}
	return nil
}

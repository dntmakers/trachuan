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

	"danny.vn/trachuan/internal/frameworks/lawinput"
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

func CheckLinks(ctx context.Context, out io.Writer, options RunOptions) (err error) {
	if out == nil {
		return fmt.Errorf("output writer is required")
	}
	options.ParserTable = options.ParserTable.Clone()
	if err = options.ParserTable.Validate(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	source, work, err := prepare()
	if err != nil {
		return err
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return hide("create run id", err)
	}
	runID := fmt.Sprintf("%x", id)
	base, err := checkedDir(filepath.Join(work, "check-links-"+runID))
	if err != nil {
		return err
	}
	if !contained(base, work) {
		return fmt.Errorf("scratch directory outside work directory")
	}
	if err = os.Mkdir(base, 0700); err != nil {
		return hide("create scratch directory", err)
	}
	defer func() {
		if removeErr := removeTemp(base); removeErr != nil && err == nil {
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
		if stepErr := runStep(ctx, base, step, request, source, io.Discard, nil, nil, options); stepErr != nil {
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

	controls, err := readStepRows[Control](frozen, base, "parse", "controls.jsonl")
	if err != nil {
		return err
	}
	artifactControls, versionKeys, err := linkCheckControls(controls, releaseVersions(frozen.registry))
	if err != nil {
		return err
	}
	indexedControls, err := linkcheck.NewControls(artifactControls, versionKeys)
	if err != nil {
		return hide("build link check controls", err)
	}

	var releases []lawRelease
	if frozen.manifest.LawReleases != nil {
		releases = *frozen.manifest.LawReleases
	}
	reportReleases := make([]CheckLinksLawRelease, 0, len(releases))
	linksByCountry := make(map[string][]knowledge.ControlLawLink, len(releases))
	projections := make(map[string]lawinput.Projection, len(releases))
	for _, entry := range releases {
		knowledgeName := lawKnowledgeInput(entry.Country)
		knowledgeBytes, readErr := frozen.read(knowledgeName, false)
		if readErr != nil {
			return readErr
		}
		parsedKnowledge, parseErr := knowledge.Parse(entry.Country, knowledgeBytes)
		if parseErr != nil {
			return hide("parse frozen knowledge "+entry.Country, parseErr)
		}
		projBytes, readErr := frozen.read(lawProjectionInput(entry.Country), false)
		if readErr != nil {
			return readErr
		}
		proj, projErr := lawinput.ParseProjection(projBytes)
		if projErr != nil {
			return hide("parse frozen law projection "+entry.Country, projErr)
		}
		reportReleases = append(reportReleases, CheckLinksLawRelease{
			Country:         entry.Country,
			Rel:             entry.Rel,
			Sequence:        entry.Sequence,
			ManifestSHA256:  entry.ManifestSHA,
			DumpSHA256:      entry.DumpSHA,
			KnowledgeSHA256: frozen.outputs[knowledgeName],
		})
		linksByCountry[entry.Country] = parsedKnowledge.ControlLawLinks
		projections[entry.Country] = proj
	}

	res, checkErr := linkcheck.Check(linksByCountry, indexedControls, projections)
	return writeCheckLinksOutcome(out, reportReleases, res, checkErr)
}

func writeCheckLinksOutcome(out io.Writer, releases []CheckLinksLawRelease, res linkcheck.Result, checkErr error) error {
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
	if checkErr != nil {
		if len(res.Records) > 0 {
			_ = writeCheckLinksReport(out, report)
		}
		return hide("validate control-law links", checkErr)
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

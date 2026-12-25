package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/knowledge"
)

var ErrDraftLinksFailed = errors.New("draft control-law links failed")

func DraftLinks(ctx context.Context, draftsPath string, out, errOut io.Writer, options RunOptions) error {
	if out == nil {
		return fmt.Errorf("output writer is required")
	}
	if errOut == nil {
		return fmt.Errorf("error writer is required")
	}
	if draftsPath == "" {
		return fmt.Errorf("drafts file path is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	rawDrafts, err := readDraftsFile(draftsPath)
	if err != nil {
		return err
	}
	drafts, err := knowledge.ParseControlLawDrafts(rawDrafts)
	if err != nil {
		var invalid *knowledge.ValidationError
		if errors.As(err, &invalid) {
			if writeErr := writeDraftErrorLines(errOut, invalid.Problems); writeErr != nil {
				return writeErr
			}
			return ErrDraftLinksFailed
		}
		return hide("parse drafts", err)
	}
	if len(drafts) == 0 {
		return nil
	}
	slices.SortFunc(drafts, func(a, b knowledge.ControlLawLink) int {
		return strings.Compare(a.ID, b.ID)
	})
	country := draftCountry(drafts[0].TargetKey)
	options.law.extraTargets = draftTargetsByCountry(drafts)

	var encoded []byte
	var failureLines []string
	stageErr := stageLinkReview(ctx, "draft-links", options, func(frozen *snapshotParseInputs, base string) error {
		loaded, loadErr := loadFrozenLawInputs(frozen, base)
		if loadErr != nil {
			return loadErr
		}
		var evalErr error
		encoded, failureLines, evalErr = evaluateDrafts(country, drafts, loaded)
		return evalErr
	})
	if stageErr != nil {
		return stageErr
	}
	if len(failureLines) > 0 {
		if writeErr := writeDraftErrorLines(errOut, failureLines); writeErr != nil {
			return writeErr
		}
		return ErrDraftLinksFailed
	}
	if _, writeErr := out.Write(encoded); writeErr != nil {
		return hide("write drafted links", writeErr)
	}
	return nil
}

func readDraftsFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, hide("open drafts file", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, hide("stat drafts file", err)
	}
	if !info.Mode().IsRegular() {
		return nil, unsafePathError{fmt.Errorf("drafts path is not a regular file")}
	}
	data, err := io.ReadAll(io.LimitReader(f, knowledge.MaxFileBytes+1))
	if err != nil {
		return nil, hide("read drafts file", err)
	}
	return data, nil
}

func draftCountry(targetKey string) string {
	cc, _, _ := strings.Cut(targetKey, ":")
	return cc
}

func draftTargetsByCountry(drafts []knowledge.ControlLawLink) map[string][]lawinput.Target {
	if len(drafts) == 0 {
		return nil
	}
	out := make(map[string][]lawinput.Target)
	for _, d := range drafts {
		cc := draftCountry(d.TargetKey)
		out[cc] = append(out[cc], lawinput.Target{DocumentKey: d.TargetKey, Anchor: d.TargetAnchor})
	}
	return out
}

func evaluateDrafts(country string, drafts []knowledge.ControlLawLink, loaded frozenLawInputs) ([]byte, []string, error) {
	targetsByCountry := make(map[string]map[lawinput.Target]lawinput.ProjectedTarget, len(loaded.projections))
	for cc, proj := range loaded.projections {
		byTarget := make(map[lawinput.Target]lawinput.ProjectedTarget, len(proj.Targets))
		for _, pt := range proj.Targets {
			byTarget[lawinput.Target{DocumentKey: pt.DocumentKey, Anchor: pt.Anchor}] = pt
		}
		targetsByCountry[cc] = byTarget
	}

	completed := make([]knowledge.ControlLawLink, len(drafts))
	draftIndexByID := make(map[string]int, len(drafts))
	draftByClaim := make(map[draftClaimIdentity]int, len(drafts))
	draftsByBatch := make(map[string][]int)
	for i, d := range drafts {
		pt, ok := targetsByCountry[country][lawinput.Target{DocumentKey: d.TargetKey, Anchor: d.TargetAnchor}]
		if !ok {
			return nil, nil, fmt.Errorf("%s: missing projected law target", d.ID)
		}
		completed[i] = linkcheck.CompleteDraft(d, loaded.indexed, pt)
		draftIndexByID[d.ID] = i
		draftByClaim[claimOf(d)] = i
		if d.Reviewed.Batch != "" {
			draftsByBatch[d.Reviewed.Batch] = append(draftsByBatch[d.Reviewed.Batch], i)
		}
	}

	encodedDrafts, err := marshalControlLawLinks(completed)
	if err != nil {
		return nil, nil, hide("encode drafted links", err)
	}
	mergedBytes, err := mergeKnowledgeYAML(loaded.rawKnowledge[country], completed)
	if err != nil {
		return nil, nil, hide("merge knowledge entries", err)
	}

	existingIdx := indexExistingKnowledge(country, loaded.files)
	failures := make([]string, len(drafts))
	var fileFailures []string
	if len(loaded.rawKnowledge[country])+len(encodedDrafts) > knowledge.MaxFileBytes {
		appendUniqueLine(&fileFailures, "file exceeds 8 MiB")
	}

	parsedMerged, parseErr := knowledge.Parse(country, mergedBytes)
	if parseErr != nil {
		var valErr *knowledge.ValidationError
		if !errors.As(parseErr, &valErr) {
			return nil, nil, hide("parse merged knowledge", parseErr)
		}
		for _, problem := range valErr.Problems {
			attributeMergedProblem(problem, drafts, draftIndexByID, draftByClaim, draftsByBatch, existingIdx, failures, &fileFailures)
		}
		if len(fileFailures) == 0 && !anyFailure(failures) {
			appendUniqueLine(&fileFailures, "merged knowledge validation failed")
		}
	}

	crossClash := false
	for i, d := range drafts {
		if failures[i] != "" {
			continue
		}
		if existingIdx.otherCountryIDs[d.ID] {
			failures[i] = d.ID + ": duplicate id"
			crossClash = true
		} else if existingIdx.otherCountryClaims[claimOf(d)] {
			failures[i] = d.ID + ": same identity as an earlier entry"
			crossClash = true
		}
	}

	if parseErr == nil && !crossClash && len(fileFailures) == 0 {
		linksByCountry := make(map[string][]knowledge.ControlLawLink, len(loaded.files))
		for cc, file := range loaded.files {
			if cc == country {
				continue
			}
			linksByCountry[cc] = file.ControlLawLinks
		}
		linksByCountry[country] = parsedMerged.ControlLawLinks

		res, checkErr := linkcheck.Check(linksByCountry, loaded.indexed, loaded.projections)
		if checkErr == nil {
			staleReason := make(map[string]int, len(res.Stale))
			for _, s := range res.Stale {
				staleReason[s.ID] = s.Reason
			}
			for i, d := range drafts {
				if reason, ok := staleReason[d.ID]; ok {
					failures[i] = fmt.Sprintf("%s: stale reason %d", d.ID, reason)
				}
			}
		} else {
			anyDraftFailed := checkDraftsIndividually(country, completed, loaded, failures)
			if !anyDraftFailed {
				return nil, nil, hide("validate control-law links", checkErr)
			}
		}
	} else if len(fileFailures) == 0 {
		checkDraftsIndividually(country, completed, loaded, failures)
	}

	lines := append([]string(nil), fileFailures...)
	for _, msg := range failures {
		if msg != "" {
			lines = append(lines, msg)
		}
	}
	if (parseErr != nil || crossClash) && len(lines) == 0 {
		lines = append(lines, "merged knowledge validation failed")
	}
	return encodedDrafts, lines, nil
}

func checkDraftsIndividually(country string, completed []knowledge.ControlLawLink, loaded frozenLawInputs, failures []string) bool {
	anyFailed := false
	for i, link := range completed {
		if failures[i] != "" {
			anyFailed = true
			continue
		}
		res, err := linkcheck.Check(
			map[string][]knowledge.ControlLawLink{country: {link}},
			loaded.indexed,
			map[string]lawinput.Projection{country: loaded.projections[country]},
		)
		if err != nil {
			failures[i] = formatDraftCheckError(link.ID, err)
			anyFailed = true
		} else if len(res.Stale) > 0 {
			failures[i] = fmt.Sprintf("%s: stale reason %d", link.ID, res.Stale[0].Reason)
			anyFailed = true
		}
	}
	return anyFailed
}

package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type PredecessorDecisionAction int

const (
	ActionLegacy PredecessorDecisionAction = iota
	ActionNewSigned
	ActionNewNoPrevious
	ActionResumeVerifyCommitted
	ActionResumeReverifySigned
	ActionResumeVerifyNoPrevious
)

func ClassifyPredecessorDecision(optedIn, existing bool, choice ReportChoice) (PredecessorDecisionAction, error) {
	if !optedIn {
		if choice.ReleaseDir != "" {
			return 0, errors.New("--previous-release-dir is only supported for opted-in gap policy runs")
		}
		return ActionLegacy, nil
	}
	hasReport := choice.Path != ""
	hasDir := choice.ReleaseDir != ""
	if choice.None && (hasReport || hasDir) {
		return 0, errors.New("use only one of --previous-report/--previous-release-dir and --no-previous-report")
	}
	if hasReport != hasDir {
		return 0, errors.New("opted-in run requires both --previous-report and --previous-release-dir, or --no-previous-report")
	}
	if !existing {
		if choice.None {
			return ActionNewNoPrevious, nil
		}
		if hasReport {
			return ActionNewSigned, nil
		}
		return 0, errors.New("a new opted-in run requires --previous-report and --previous-release-dir, or --no-previous-report")
	}
	if !choice.given() {
		return ActionResumeVerifyCommitted, nil
	}
	if choice.None {
		return ActionResumeVerifyNoPrevious, nil
	}
	return ActionResumeReverifySigned, nil
}

type preparedSignedPredecessor struct {
	reportBytes        []byte
	manifestBytes      []byte
	bundleBytes        []byte
	findingsBytes      []byte
	stageDir           string
	stagedIdentityPath string
	verified           releasechange.VerifiedPredecessor
	totalBytes         uint64
}

func (p *preparedSignedPredecessor) Cleanup() {
	if p != nil && p.stageDir != "" {
		_ = os.RemoveAll(p.stageDir)
		p.stageDir = ""
		p.stagedIdentityPath = ""
	}
}

type optInDecisionInput struct {
	Action         PredecessorDecisionAction
	Country, Rel   string
	Snapshot       *stage.Snapshot
	Artifacts      artifact.Store
	Prepared       *preparedSignedPredecessor
	CheckDiskSpace func(path string, needed uint64) error
}

func prepareSignedPredecessor(ctx context.Context, d Deps, cc, rel string, choice ReportChoice) (*preparedSignedPredecessor, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.Artifacts.Root == "" {
		return nil, errors.New("signed predecessor requires an artifact root")
	}
	if err := releasechange.ValidateCurrentOptInRelease(cc, rel); err != nil {
		return nil, err
	}
	if choice.Path == "" || choice.ReleaseDir == "" || choice.None {
		return nil, errors.New("signed predecessor requires both --previous-report and --previous-release-dir")
	}
	reportBytes, err := readFileNoFollowBounded(ctx, choice.Path, releasechange.ReportSizeLimit)
	if err != nil {
		return nil, fmt.Errorf("read previous report: %w", err)
	}
	report, err := evaluation.ParseDecisionReport(reportBytes)
	if err != nil {
		return nil, err
	}
	if report.Country != cc {
		return nil, fmt.Errorf("previous report country %q is not %q", report.Country, cc)
	}
	if err = releasechange.ValidateHistoricalRelease(report.Rel); err != nil {
		return nil, fmt.Errorf("previous report: %w", err)
	}
	if order, cmpErr := releasechange.CompareVerifiedReleases(report.Rel, rel); cmpErr != nil || order >= 0 {
		return nil, fmt.Errorf("previous report release %s is not below %s", report.Rel, rel)
	}
	dirfd, err := openDirNoFollow(ctx, choice.ReleaseDir)
	if err != nil {
		return nil, fmt.Errorf("open previous release dir: %w", err)
	}
	defer func() { _ = unix.Close(dirfd) }()
	manifestBytes, err := readMemberNoFollowBounded(ctx, dirfd, releasechange.PredecessorManifestFile, releasechange.ManifestSizeLimit)
	if err != nil {
		return nil, fmt.Errorf("read predecessor manifest: %w", err)
	}
	bundleBytes, err := readMemberNoFollowBounded(ctx, dirfd, releasechange.PredecessorBundleFile, releasechange.BundleSizeLimit)
	if err != nil {
		return nil, fmt.Errorf("read predecessor bundle: %w", err)
	}
	verifier := d.VerifyRelease
	if verifier == nil {
		verifier = releaseverify.Verify
	}
	res, err := verifier(ctx, releaseverify.Law, cc, report.Rel, manifestBytes, bundleBytes)
	if err != nil {
		return nil, fmt.Errorf("verify signed predecessor: %w", err)
	}
	if res == nil || !bytes.Equal(res.ManifestBytes, manifestBytes) || !bytes.Equal(res.BundleBytes, bundleBytes) {
		return nil, errors.New("verified predecessor bytes differ from read inputs")
	}
	manifest, err := releasechange.ExtractVerifiedManifest(res, cc, report.Rel)
	if err != nil {
		return nil, err
	}
	if _, _, err = releasechange.VerifyPredecessorReport(reportBytes, manifest, rel); err != nil {
		return nil, err
	}
	checkDisk := d.CheckDiskSpace
	if checkDisk == nil {
		checkDisk = checkCapsuleDiskSpace
	}
	otherBytes := uint64(len(reportBytes) + len(manifestBytes) + len(bundleBytes))
	prepared := &preparedSignedPredecessor{
		reportBytes:   reportBytes,
		manifestBytes: manifestBytes,
		bundleBytes:   bundleBytes,
		totalBytes:    otherBytes,
	}
	var validatedIdentity *releasechange.ValidatedIdentity
	if manifest.HasEvidence {
		findingsBytes, readErr := readMemberNoFollowBounded(ctx, dirfd, releasechange.PredecessorFindingsFile, releasechange.FindingsSizeLimit)
		if readErr != nil {
			return nil, fmt.Errorf("read predecessor findings: %w", readErr)
		}
		if _, _, findingsErr := releasechange.ValidatePredecessorFindings(findingsBytes, manifest, rel); findingsErr != nil {
			return nil, findingsErr
		}
		otherBytes += uint64(len(findingsBytes))
		prepared.findingsBytes = findingsBytes
		stageRoot := filepath.Join(d.Artifacts.Root, ".tmp")
		if mkErr := os.MkdirAll(stageRoot, 0700); mkErr != nil {
			return nil, fmt.Errorf("create predecessor staging root: %w", mkErr)
		}
		stageDir, stagedPath, validatedID, stageErr := stageIdentityNoFollow(ctx, dirfd, stageRoot, checkDisk, otherBytes)
		if stageErr != nil {
			return nil, stageErr
		}
		prepared.stageDir = stageDir
		prepared.stagedIdentityPath = stagedPath
		prepared.totalBytes = otherBytes + uint64(validatedID.Bytes())
		if bindErr := releasechange.CheckIdentityBindings(validatedID, manifest); bindErr != nil {
			prepared.Cleanup()
			return nil, bindErr
		}
		validatedIdentity = &validatedID
	} else if err = checkDisk(d.Artifacts.Root, otherBytes); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		prepared.Cleanup()
		return nil, err
	}
	verified, err := releasechange.VerifySignedPredecessor(res, cc, rel, reportBytes, prepared.findingsBytes, validatedIdentity)
	if err != nil {
		prepared.Cleanup()
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		prepared.Cleanup()
		return nil, err
	}
	prepared.verified = verified
	return prepared, nil
}

func decideOptedIn(ctx context.Context, in optInDecisionInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.Snapshot.GapPolicy == nil {
		return errors.New("opted-in decision requires gap policy")
	}
	if err := in.Snapshot.GapPolicy.ValidateOptedIn(); err != nil {
		return fmt.Errorf("validate gap policy: %w", err)
	}
	if err := releasechange.ValidateCurrentOptInRelease(in.Country, in.Rel); err != nil {
		return err
	}
	switch in.Action {
	case ActionNewNoPrevious:
		if err := requireDecisionSelectionVersion(in.Snapshot.SourceList); err != nil {
			return err
		}
		verified, err := releasechange.VerifyNoPreviousPredecessor(in.Country, in.Rel)
		if err != nil {
			return err
		}
		proof := verified.Proof()
		lock := verified.LockedPredecessor()
		in.Snapshot.PreviousReport = &stage.PreviousReport{SHA256: stage.NoPreviousReport}
		in.Snapshot.PredecessorProof = &proof
		in.Snapshot.LockedPredecessor = &lock
		return nil
	case ActionNewSigned:
		if err := requireDecisionSelectionVersion(in.Snapshot.SourceList); err != nil {
			return err
		}
		if in.Prepared == nil || !in.Prepared.verified.Verified() {
			return errors.New("verified signed predecessor preparation is required")
		}
		decision, err := freezeSignedPredecessor(ctx, in.Artifacts, in.CheckDiskSpace, in.Prepared)
		if err != nil {
			return err
		}
		proof := in.Prepared.verified.Proof()
		lock := in.Prepared.verified.LockedPredecessor()
		candidate := *in.Snapshot
		candidate.PreviousReport = &decision
		candidate.PredecessorProof = &proof
		candidate.LockedPredecessor = &lock
		loaded, err := releasechange.LoadVerifiedPredecessor(ctx, in.Artifacts, stage.Run{Country: in.Country, Rel: in.Rel, Snapshot: candidate})
		if err != nil {
			return fmt.Errorf("verify published predecessor capsule: %w", err)
		}
		if loaded.Proof() != proof || loaded.LockedPredecessor() != lock {
			return errors.New("published predecessor capsule differs from verified proof")
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		in.Snapshot.PreviousReport = &decision
		in.Snapshot.PredecessorProof = &proof
		in.Snapshot.LockedPredecessor = &lock
		return nil
	case ActionResumeVerifyCommitted:
		_, err := releasechange.LoadVerifiedPredecessor(ctx, in.Artifacts, stage.Run{Country: in.Country, Rel: in.Rel, Snapshot: *in.Snapshot})
		return err
	case ActionResumeVerifyNoPrevious:
		loaded, err := releasechange.LoadVerifiedPredecessor(ctx, in.Artifacts, stage.Run{Country: in.Country, Rel: in.Rel, Snapshot: *in.Snapshot})
		if err != nil {
			return err
		}
		if loaded.State != "no_previous" {
			return errors.New("run has a signed predecessor decision; --no-previous-report cannot replace it")
		}
		return nil
	case ActionResumeReverifySigned:
		if in.Prepared == nil || !in.Prepared.verified.Verified() {
			return errors.New("verified signed predecessor preparation is required for resume")
		}
		loaded, err := releasechange.LoadVerifiedPredecessor(ctx, in.Artifacts, stage.Run{Country: in.Country, Rel: in.Rel, Snapshot: *in.Snapshot})
		if err != nil {
			return err
		}
		if loaded.State != "signed" || loaded.Proof() != in.Prepared.verified.Proof() || loaded.LockedPredecessor() != in.Prepared.verified.LockedPredecessor() {
			return errors.New("supplied signed predecessor differs from committed proof")
		}
		return nil
	default:
		return errors.New("invalid opted-in predecessor decision action")
	}
}

func requireDecisionSelectionVersion(raw []byte) error {
	list, err := source.Parse(raw)
	if err != nil {
		return fmt.Errorf("parse frozen source list: %w", err)
	}
	if list.VBPL.SelectionVersion == 0 {
		return errors.New("selection version 0 does not support previous report decisions")
	}
	return nil
}

func freezeSignedPredecessor(ctx context.Context, artifacts artifact.Store, checkDisk func(string, uint64) error, prepared *preparedSignedPredecessor) (stage.PreviousReport, error) {
	if err := ctx.Err(); err != nil {
		return stage.PreviousReport{}, err
	}
	if checkDisk == nil {
		checkDisk = checkCapsuleDiskSpace
	}
	if err := checkDisk(artifacts.Root, prepared.totalBytes); err != nil {
		return stage.PreviousReport{}, err
	}
	result, err := artifacts.PublishContent(ctx, previousReportStage, releasechange.PredecessorCapsuleRecipeHash(), func(dir string) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		files := map[string][]byte{
			stage.PreviousReportFile:              prepared.reportBytes,
			releasechange.PredecessorManifestFile: prepared.manifestBytes,
			releasechange.PredecessorBundleFile:   prepared.bundleBytes,
		}
		if prepared.verified.HasEvidence {
			files[releasechange.PredecessorFindingsFile] = prepared.findingsBytes
		}
		for name, data := range files {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		if prepared.verified.HasEvidence {
			return copyVerifiedStagedFile(ctx, prepared.stagedIdentityPath, filepath.Join(dir, releasechange.PredecessorIdentityFile), prepared.verified.IdentitySHA256, releasechange.IdentitySizeLimit)
		}
		return ctx.Err()
	})
	if err != nil {
		return stage.PreviousReport{}, fmt.Errorf("store predecessor capsule: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return stage.PreviousReport{}, err
	}
	if result.SHA256 != prepared.verified.ArtifactSHA256 {
		return stage.PreviousReport{}, errors.New("published predecessor capsule digest differs from verified pins")
	}
	return stage.PreviousReport{SHA256: prepared.verified.ReportSHA256, Path: result.Path}, nil
}

func cloneGapPolicy(p *stage.GapPolicy) *stage.GapPolicy {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Migrations != nil {
		cp.Migrations = append([]stage.GapMigration(nil), p.Migrations...)
	}
	return &cp
}

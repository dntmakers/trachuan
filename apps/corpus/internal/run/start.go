package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

const runStartLockClass = 1920298593

func workflowOpen(ctx context.Context, d Deps, id string) (bool, error) {
	desc, err := d.Temporal.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		var missing *serviceerror.NotFound
		if errors.As(err, &missing) {
			return false, nil
		}
		return false, fmt.Errorf("describe workflow: %w", err)
	}
	return desc.WorkflowExecutionInfo.GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, nil
}

func validateStartRel(optedIn bool, cc, rel string) error {
	if optedIn {
		return releasechange.ValidateCurrentOptInRelease(cc, rel)
	}
	return validateRel(rel)
}

func Start(ctx context.Context, d Deps, cc, rel, until, previousManifest string) error {
	if !regexp.MustCompile(`^[a-z]{2}$`).MatchString(cc) {
		return fmt.Errorf("invalid country %q", cc)
	}
	if len(d.Stages) == 0 {
		return errors.New("no compiled stages")
	}
	if until != "" && !containsStage(d.Stages, until) {
		return fmt.Errorf("unknown until stage %q", until)
	}
	if d.RecipesFor == nil {
		return errors.New("recipe function is required")
	}
	if !json.Valid(d.SourceList) {
		return errors.New("invalid source list JSON")
	}
	if d.GapPolicy != nil {
		if err := d.GapPolicy.ValidateOptedIn(); err != nil {
			return fmt.Errorf("validate gap policy: %w", err)
		}
	}
	if d.DB == nil {
		return errors.New("workshop database is required")
	}
	preExisting, preOptedIn := false, d.GapPolicy != nil
	preRow, lookupErr := store.New(d.DB).GetRun(ctx, store.GetRunParams{Country: cc, Rel: rel})
	if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
		return fmt.Errorf("lookup run: %w", lookupErr)
	}
	if lookupErr == nil && preRow.Generation > 0 {
		preExisting = true
		var preSnap stage.Snapshot
		if err := json.Unmarshal(preRow.Snapshot, &preSnap); err != nil {
			return fmt.Errorf("decode snapshot: %w", err)
		}
		if d.GapPolicy != nil && !reflect.DeepEqual(d.GapPolicy, preSnap.GapPolicy) {
			return errors.New("cannot change frozen gap policy on existing run")
		}
		preOptedIn = preSnap.GapPolicy != nil
	}
	if err := validateStartRel(preOptedIn, cc, rel); err != nil {
		return err
	}
	preAction, err := ClassifyPredecessorDecision(preOptedIn, preExisting, d.PreviousReport)
	if err != nil {
		return err
	}
	var prepared *preparedSignedPredecessor
	if preAction == ActionNewSigned || preAction == ActionResumeReverifySigned {
		prepared, err = prepareSignedPredecessor(ctx, d, cc, rel, d.PreviousReport)
		if err != nil {
			return err
		}
		defer prepared.Cleanup()
	}
	sum := sha256.Sum256(d.SourceList)
	version := workerVersion()
	snap := stage.Snapshot{SourceList: d.SourceList, SourceListHash: hex.EncodeToString(sum[:]), Stages: includedStages(d.Stages, until, 0), TaxonomyVersion: "none", WorkerVersion: version, PreviousManifest: previousManifest}
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin start: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, runStartLockClass, cc+":"+rel); err != nil {
		return fmt.Errorf("lock run creation: %w", err)
	}
	q := store.New(tx)
	row, err := q.GetRunForUpdate(ctx, store.GetRunForUpdateParams{Country: cc, Rel: rel})
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return fmt.Errorf("lock run: %w", err)
	}
	existing := !missing && row.Generation > 0
	oldStageCount := 0
	optedIn := d.GapPolicy != nil
	if existing {
		snap = stage.Snapshot{}
		if err = json.Unmarshal(row.Snapshot, &snap); err != nil {
			return fmt.Errorf("decode snapshot: %w", err)
		}
		if d.GapPolicy != nil && !reflect.DeepEqual(d.GapPolicy, snap.GapPolicy) {
			return errors.New("cannot change frozen gap policy on existing run")
		}
		optedIn = snap.GapPolicy != nil
		oldStageCount = len(snap.Stages)
	} else if optedIn {
		snap.GapPolicy = cloneGapPolicy(d.GapPolicy)
	}
	if err = validateStartRel(optedIn, cc, rel); err != nil {
		return err
	}
	action, err := ClassifyPredecessorDecision(optedIn, existing, d.PreviousReport)
	if err != nil {
		return err
	}
	if (action == ActionNewSigned || action == ActionResumeReverifySigned) && prepared == nil {
		return errors.New("run state changed before lock; retry start")
	}
	if err = freezeClassificationSet(ctx, d, cc, &snap, existing); err != nil {
		return err
	}
	var raw []byte
	if missing {
		raw, err = json.Marshal(snap)
		if err != nil {
			return fmt.Errorf("encode snapshot: %w", err)
		}
		if err = q.CreateRun(ctx, store.CreateRunParams{Country: cc, Rel: rel, Snapshot: raw}); err != nil {
			return fmt.Errorf("create run: %w", err)
		}
		row, err = q.GetRunForUpdate(ctx, store.GetRunForUpdateParams{Country: cc, Rel: rel})
		if err != nil {
			return fmt.Errorf("lock run: %w", err)
		}
	}
	codes, err := q.ListBlockingRunFailureCodes(ctx, store.ListBlockingRunFailureCodesParams{RunID: row.ID, Codes: stage.BlockingFailureCodes()})
	if err != nil {
		return fmt.Errorf("list blocking run failures: %w", err)
	}
	if len(codes) > 0 {
		return fmt.Errorf("cannot start run with failure %s", strings.Join(codes, ", "))
	}
	if row.State == "evaluated" || row.State == "released" {
		return fmt.Errorf("cannot start %s run", row.State)
	}
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	if row.State == "starting" && now.Sub(row.UpdatedAt) < 2*time.Minute {
		return errors.New("run is already starting")
	}
	id := WorkflowID(cc, rel)
	open, openErr := workflowOpen(ctx, d, id)
	if openErr != nil {
		return openErr
	}
	if open {
		return errors.New("workflow is open; use corpus cancel or corpus recover")
	}
	var decisionNote string
	if optedIn {
		err = decideOptedIn(ctx, optInDecisionInput{Action: action, Country: cc, Rel: rel, Snapshot: &snap, Artifacts: d.Artifacts, Prepared: prepared, CheckDiskSpace: d.CheckDiskSpace})
	} else {
		decisionNote, err = decide(ctx, decisionInput{Choice: d.PreviousReport, Existing: existing, Country: cc, Rel: rel, Snapshot: &snap, Artifacts: d.Artifacts, HasEvalItem: func(ctx context.Context) (bool, error) {
			return hasEvalItem(ctx, q, row.ID)
		}})
	}
	if err != nil {
		return err
	}
	snap, err = freezeStartSnapshot(snap, includedStages(d.Stages, until, oldStageCount), existing, d.RecipesFor)
	if err != nil {
		return err
	}
	if snap.ClassificationSetSHA256 != "" && snap.Recipes["build"] == "" {
		return fmt.Errorf("classification set selection requires a frozen build recipe")
	}
	raw, err = json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	plan, err := planRetry(ctx, q, row.ID, cc, snap.Stages)
	if err != nil {
		return err
	}
	next := d.Stages[0]
	if row.NextStage != nil {
		if *row.NextStage == "" {
			if oldStageCount >= len(snap.Stages) {
				if len(plan.items) == 0 {
					return errors.New("run is complete")
				}
				next = snap.Stages[plan.rewind]
			} else {
				next = snap.Stages[oldStageCount]
			}
		} else {
			next = *row.NextStage
		}
	}
	if !containsStage(d.Stages, next) {
		return fmt.Errorf("unknown next stage %q", next)
	}
	if !containsStage(snap.Stages, next) {
		return fmt.Errorf("resume stage %q is not included in snapshot", next)
	}
	if len(plan.items) > 0 {
		for i, name := range snap.Stages {
			if name == next && plan.rewind < i {
				next = snap.Stages[plan.rewind]
				break
			}
		}
	}
	if until != "" {
		nextIndex, untilIndex := -1, -1
		for i, name := range d.Stages {
			if name == next {
				nextIndex = i
			}
			if name == until {
				untilIndex = i
			}
		}
		if untilIndex < nextIndex {
			return fmt.Errorf("until stage %q is before resume stage %q", until, next)
		}
	}
	if len(plan.items) > 0 {
		if err = applyRetry(ctx, q, row.ID, row.Generation+1, snap.Stages, plan); err != nil {
			return err
		}
	}
	var untilPtr *string
	if until != "" {
		untilPtr = &until
	}
	if err = q.StartRun(ctx, store.StartRunParams{ID: row.ID, NextStage: &next, UntilStage: untilPtr, WorkflowID: &id, Snapshot: raw}); err != nil {
		return fmt.Errorf("mark starting: %w", err)
	}
	if len(plan.items) > 0 {
		message := plan.message(snap.Stages)
		if err = q.SetRunMessage(ctx, store.SetRunMessageParams{ID: row.ID, Message: &message}); err != nil {
			return fmt.Errorf("record retry message: %w", err)
		}
	}
	if err = q.ResetFailedItems(ctx, store.ResetFailedItemsParams{RunID: row.ID, Stage: next}); err != nil {
		return fmt.Errorf("reset failed items: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit start: %w", err)
	}
	if decisionNote != "" && d.Notice != nil {
		d.Notice(decisionNote)
	}
	taskQueue := d.TaskQueue
	if taskQueue == "" {
		taskQueue = TaskQueue
	}
	_, err = d.Temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: id, TaskQueue: taskQueue, WorkflowIDConflictPolicy: enumspb.WORKFLOW_ID_CONFLICT_POLICY_FAIL, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE}, WorkflowName, BuildInput{RunID: row.ID, Country: cc, Rel: rel, Generation: int(row.Generation) + 1, Stage: next, Until: until, Begin: true, HistoryLimit: 5000, BatchesInFlight: d.BatchesInFlight, FetchBatchesInFlight: d.FetchBatchesInFlight, HeartbeatTimeout: d.HeartbeatTimeout})
	if err != nil {
		var already *serviceerror.WorkflowExecutionAlreadyStarted
		if errors.As(err, &already) {
			return fmt.Errorf("workflow is open; use corpus cancel or corpus recover: %w", err)
		}
		return fmt.Errorf("start workflow: %w", err)
	}
	return nil
}

func hasEvalItem(ctx context.Context, q *store.Queries, runID int64) (bool, error) {
	counts, err := q.ListRunItemCounts(ctx, runID)
	if err != nil {
		return false, fmt.Errorf("list run items: %w", err)
	}
	for _, count := range counts {
		if count.Stage == "eval" {
			return true, nil
		}
	}
	return false, nil
}

func workerVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	version, dirty := "unknown", false
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			version = setting.Value
		}
		if setting.Key == "vcs.modified" && setting.Value == "true" {
			dirty = true
		}
	}
	if dirty {
		version += "+dirty"
	}
	return version
}

func containsStage(stages []string, name string) bool {
	for _, s := range stages {
		if s == name {
			return true
		}
	}
	return false
}

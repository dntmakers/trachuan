package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type releaseRun struct {
	ID                  int64  `json:"id"`
	Complete            bool   `json:"complete"`
	ExpectedItems       int64  `json:"expected_items"`
	IncompleteItems     int64  `json:"incomplete_items"`
	UnacceptedGaps      int64  `json:"unaccepted_gaps"`
	BuildArtifactSHA256 string `json:"build_artifact_sha256"`

	EvalReportSHA256        string           `json:"eval_report_sha256,omitempty"`
	PreviousReportSHA256    string           `json:"previous_report_sha256,omitempty"`
	FindingsSHA256          string           `json:"findings_sha256,omitempty"`
	IdentitySHA256          string           `json:"identity_sha256,omitempty"`
	ChangesSHA256           string           `json:"changes_sha256,omitempty"`
	GapPolicy               *stage.GapPolicy `json:"gap_policy,omitempty"`
	EffectiveUnacceptedGaps *int64           `json:"effective_unaccepted_gaps,omitempty"`
	StageGapsSHA256         string           `json:"stage_gaps_sha256,omitempty"`
}

func readReleaseRun(ctx context.Context, cc, rel, url string, row map[string]json.RawMessage, artifacts artifact.Store) (releaseRun, error) {
	cfg, err := releaseRowPoolConfig(workshopPoolParser, url, "")
	if err != nil {
		return releaseRun{}, err
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return releaseRun{}, fmt.Errorf("open release workshop failed")
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return releaseRun{}, fmt.Errorf("open release run snapshot failed")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	run, err := q.GetRun(ctx, store.GetRunParams{Country: cc, Rel: rel})
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release run failed")
	}
	var snapshot stage.Snapshot
	if err = json.Unmarshal(run.Snapshot, &snapshot); err != nil {
		return releaseRun{}, fmt.Errorf("decode release run snapshot: %w", err)
	}
	if err = releasechange.RefuseUnsupportedGapPolicy(snapshot.GapPolicy, 0); err != nil {
		return releaseRun{}, err
	}
	summary := releaseRun{ID: run.ID, Complete: run.State == "evaluated" || run.State == "released"}
	counts, err := q.ListRunItemCounts(ctx, run.ID)
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release item counts failed")
	}
	for _, count := range counts {
		summary.ExpectedItems += count.Count
		if count.State != "done" && count.State != "gap" {
			summary.IncompleteItems += count.Count
		}
	}
	gaps, err := q.ListRunGaps(ctx, store.ListRunGapsParams{Country: cc, Rel: rel})
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release gaps failed")
	}
	gapItems := map[string]bool{}
	for _, gap := range gaps {
		gapItems[gap.Stage+"\x00"+gap.ItemKey] = true
		if gap.AcceptedAt == nil {
			summary.UnacceptedGaps++
		}
	}
	raw, err := q.GetBuildInventory(ctx, run.ID)
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release build inventory failed")
	}
	var inventory struct {
		Items []releaseItem `json:"items"`
	}
	if err = json.Unmarshal(raw, &inventory); err != nil {
		return releaseRun{}, fmt.Errorf("decode release inventory: %w", err)
	}
	var inputHash, recipeHash string
	if json.Unmarshal(row["build_input_hash"], &inputHash) != nil || json.Unmarshal(row["build_recipe_hash"], &recipeHash) != nil {
		return releaseRun{}, fmt.Errorf("invalid release build hashes")
	}
	for _, item := range inventory.Items {
		if item.State == "gap" && !gapItems[item.Stage+"\x00"+item.Key] {
			summary.Complete = false
		}
		if item.Stage == "build" && item.Key == cc+"/"+rel && item.State == "done" && item.InputHash == inputHash && item.RecipeHash == recipeHash {
			summary.BuildArtifactSHA256 = item.ArtifactHash
		}
	}
	if summary.BuildArtifactSHA256 == "" {
		return releaseRun{}, fmt.Errorf("release does not match the run's done build")
	}
	if err = verifyOptedInRelease(&summary, snapshot, cc+"/"+rel, inventory.Items, gaps, artifacts); err != nil {
		return releaseRun{}, err
	}
	evidenceDone, err := applyReleaseDecision(&summary, cc, rel, snapshot, inventory.Items, artifacts)
	if err != nil {
		return releaseRun{}, err
	}
	unaccepted := summary.UnacceptedGaps
	if summary.EffectiveUnacceptedGaps != nil {
		unaccepted = *summary.EffectiveUnacceptedGaps
	}
	summary.Complete = summary.Complete && evidenceDone && summary.ExpectedItems > 0 && summary.IncompleteItems == 0 && unaccepted == 0
	return summary, nil
}

func verifyOptedInRelease(summary *releaseRun, snapshot stage.Snapshot, key string, items []releaseItem, gaps []store.Gap, artifacts artifact.Store) error {
	if snapshot.GapPolicy == nil {
		return nil
	}
	digest, err := verifyReleaseGapInventory(artifacts, items, gaps, key, summary.BuildArtifactSHA256, snapshot.GapPolicy, snapshot.Recipes)
	if err != nil {
		return err
	}
	effective, err := releaseEffectiveGaps(gaps, snapshot.GapPolicy)
	if err != nil {
		return err
	}
	summary.GapPolicy = snapshot.GapPolicy
	summary.StageGapsSHA256 = digest
	summary.EffectiveUnacceptedGaps = &effective
	return nil
}

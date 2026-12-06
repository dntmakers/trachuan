package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type CommittedComponent struct {
	FetchSHA256                    string
	Diagnostic                     bool
	Document                       *Document
	Text, Body, Provisions, Report []byte
}

func ComponentServingAuthority(ctx context.Context, env stage.Env, run stage.Run) (membership.ComponentAuthority, error) {
	var empty membership.ComponentAuthority
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return empty, fmt.Errorf("begin component authority: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	authority, err := ComponentServingAuthorityInTransaction(ctx, tx, run)
	if err != nil {
		return empty, err
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, fmt.Errorf("commit component authority: %w", err)
	}
	return authority, nil
}

func ComponentServingAuthorityInTransaction(ctx context.Context, tx pgx.Tx, run stage.Run) (membership.ComponentAuthority, error) {
	var empty membership.ComponentAuthority
	q := store.New(tx)
	if _, err := lockedComponentSnapshot(ctx, q, run); err != nil {
		return empty, err
	}
	contract, err := stage.ExtractContract(run.Snapshot, run.Snapshot.Recipes["extract"])
	if err != nil || (contract != stage.ExtractRecordComponents && contract != stage.ExtractRecordComponentsV2) {
		return empty, fmt.Errorf("invalid component contract")
	}
	authority, err := membership.ReadComponentAuthority(ctx, q, run.ID, run.Snapshot.SourceList, run.Snapshot.Stages, run.Snapshot.Recipes["fetch"])
	if err != nil {
		var pending *membership.PendingFetchError
		if errors.As(err, &pending) {
			return empty, stage.Retryable(fmt.Errorf("component fetch authority: %w", err))
		}
		return empty, fmt.Errorf("component fetch authority: %w", err)
	}
	return authority, nil
}

func ComponentServingItem(ctx context.Context, env stage.Env, run stage.Run, key string) (membership.ComponentItem, error) {
	var empty membership.ComponentItem
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return empty, fmt.Errorf("begin component item: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	if _, err = lockedComponentSnapshot(ctx, q, run); err != nil {
		return empty, err
	}
	contract, err := stage.ExtractContract(run.Snapshot, run.Snapshot.Recipes["extract"])
	if err != nil || (contract != stage.ExtractRecordComponents && contract != stage.ExtractRecordComponentsV2) {
		return empty, fmt.Errorf("invalid component contract")
	}
	item, err := componentServingItem(ctx, q, run, key, contract)
	if err != nil {
		return empty, err
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, fmt.Errorf("commit component item: %w", err)
	}
	return item, nil
}

func componentServingItem(ctx context.Context, q *store.Queries, run stage.Run, key, contract string) (membership.ComponentItem, error) {
	fetchRecipe := run.Snapshot.Recipes["fetch"]
	if contract == stage.ExtractRecordComponentsV2 {
		row, err := q.GetComponentPlannedIdentity(ctx, store.GetComponentPlannedIdentityParams{RunID: run.ID, ItemKey: key})
		if err == nil && row.ComponentAction == nil {
			return membership.ComponentItem{}, fmt.Errorf("component planned action is unset for %q", key)
		}
		if err == nil {
			planned, plannedErr := membership.NewPlannedComponent(row.ComponentAction, row.ComponentScopeHash, row.ComponentFetchSha256)
			if plannedErr != nil {
				return membership.ComponentItem{}, plannedErr
			}
			item, readErr := membership.ReadComponentItem(ctx, q, run.ID, run.Snapshot.SourceList, run.Snapshot.Stages, fetchRecipe, key, planned)
			return item, componentFetchAuthorityError(readErr)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return membership.ComponentItem{}, fmt.Errorf("read component planned identity: %w", err)
		}
	}
	authority, err := membership.ReadComponentAuthority(ctx, q, run.ID, run.Snapshot.SourceList, run.Snapshot.Stages, fetchRecipe)
	if err != nil {
		return membership.ComponentItem{}, componentFetchAuthorityError(err)
	}
	return authority.Item(key)
}

func componentFetchAuthorityError(err error) error {
	if err == nil {
		return nil
	}
	var pending *membership.PendingFetchError
	if errors.As(err, &pending) {
		return stage.Retryable(fmt.Errorf("component fetch authority: %w", err))
	}
	return fmt.Errorf("component fetch authority: %w", err)
}

func ComponentFetchPending(ctx context.Context, env stage.Env, run stage.Run, key string) error {
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return fmt.Errorf("begin fetch state check: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	if _, err = lockedComponentSnapshot(ctx, q, run); err != nil {
		return err
	}
	row, err := q.GetRunItemCommitted(ctx, store.GetRunItemCommittedParams{RunID: run.ID, Stage: "fetch", ItemKey: key})
	if err != nil {
		return fmt.Errorf("load component fetch state: %w", err)
	}
	if row.State == "pending" {
		return stage.Retryable(fmt.Errorf("fetch item %q is pending", key))
	}
	return nil
}

func ReadCommittedComponent(ctx context.Context, env stage.Env, run stage.Run, key, expectedHash string) (CommittedComponent, error) {
	if env.DB == nil {
		return CommittedComponent{}, fmt.Errorf("missing workshop database")
	}
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return CommittedComponent{}, fmt.Errorf("begin committed component read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	actual, err := lockedComponentSnapshot(ctx, q, run)
	if err != nil {
		return CommittedComponent{}, err
	}
	recipe := run.Snapshot.Recipes["extract"]
	contract, err := stage.ExtractContract(run.Snapshot, recipe)
	if err != nil || (contract != stage.ExtractRecordComponents && contract != stage.ExtractRecordComponentsV2) {
		return CommittedComponent{}, fmt.Errorf("invalid component contract")
	}
	item, err := committedExtractAuthority(ctx, tx, run.ID, key, expectedHash, recipe)
	if err != nil {
		return CommittedComponent{}, err
	}
	component, err := componentServingItem(ctx, q, run, key, contract)
	if err != nil {
		return CommittedComponent{}, err
	}
	input := component.Input
	dir := env.Artifacts.Abs(item.Path)
	if component.Action == "absent" {
		result, verifyErr := admitCommittedComponent(committedComponentEvidence{ctx: ctx, dir: dir, manifestHash: item.SHA256, key: key, snapshot: string(actual), itemRecipe: item.RecipeHash, inputHash: item.InputHash, absence: &verifiedFetchAbsence{Key: key}})
		if verifyErr != nil {
			return CommittedComponent{}, fmt.Errorf("verify absent component: %w", verifyErr)
		}
		if !result.diagnostic {
			return CommittedComponent{}, fmt.Errorf("expected absent diagnostic")
		}
		if err = tx.Commit(ctx); err != nil {
			return CommittedComponent{}, fmt.Errorf("commit component diagnostic: %w", err)
		}
		return CommittedComponent{Diagnostic: true}, nil
	}
	if component.Action != "present" {
		return CommittedComponent{}, fmt.Errorf("component fetch is not an active committed item")
	}
	fetchDir := env.Artifacts.Abs(input.Path)
	fetchHash := input.Sha256
	manifestLimit := int64(-1)
	if contract == stage.ExtractRecordComponentsV2 {
		manifestLimit = ComponentFetchManifestLimit
	}
	if _, err = artifact.VerifyFetchBounded(ctx, fetchDir, fetchHash, manifestLimit); err != nil {
		return CommittedComponent{}, fmt.Errorf("verify component fetch artifact: %w", err)
	}
	document, err := ReadVerifiedDocument(ctx, fetchDir, key, fetchHash, contract)
	if err != nil {
		return CommittedComponent{}, fmt.Errorf("read component fetch document: %w", err)
	}
	proofs, err := committedAppendixEvidence(ctx, run.Snapshot, key, dir, item.SHA256, fetchDir, fetchHash, &document)
	if err != nil {
		return CommittedComponent{}, err
	}
	result, err := admitCommittedComponent(committedComponentEvidence{ctx: ctx, dir: dir, manifestHash: item.SHA256, key: key, snapshot: string(actual), itemRecipe: item.RecipeHash, inputHash: item.InputHash, fetchHash: fetchHash, fetchDir: fetchDir, document: &document, appendixEvidence: proofs})
	if err != nil {
		return CommittedComponent{}, fmt.Errorf("verify committed component: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return CommittedComponent{}, fmt.Errorf("commit component read: %w", err)
	}
	return CommittedComponent{FetchSHA256: fetchHash, Document: &document, Text: result.members.text, Body: result.members.body, Provisions: result.members.provisions, Report: result.members.report}, nil
}

func lockedComponentSnapshot(ctx context.Context, q *store.Queries, run stage.Run) ([]byte, error) {
	locked, err := q.GetControlRunForUpdate(ctx, run.ID)
	if err != nil {
		return nil, fmt.Errorf("load component run: %w", err)
	}
	if int(locked.Generation) != run.Generation {
		return nil, stage.ErrSuperseded
	}
	var snapshot stage.Snapshot
	if err = json.Unmarshal(locked.Snapshot, &snapshot); err != nil {
		return nil, fmt.Errorf("decode component snapshot: %w", err)
	}
	actual, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	expected, err := json.Marshal(run.Snapshot)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(actual, expected) {
		return nil, fmt.Errorf("component snapshot changed")
	}
	return actual, nil
}

type committedQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type committedExtract struct {
	Path, SHA256, InputHash, RecipeHash string
}

func committedExtractAuthority(ctx context.Context, db committedQuery, runID int64, key, expectedHash, expectedRecipe string) (committedExtract, error) {
	var state, itemStage, itemKey, itemInput, itemRecipe, artifactStage, artifactKey, artifactInput, artifactRecipe, path, hash string
	err := db.QueryRow(ctx, `SELECT i.state, i.stage, i.item_key, COALESCE(i.input_hash,''), COALESCE(i.recipe_hash,''), COALESCE(a.stage,''), COALESCE(a.item_key,''), COALESCE(a.input_hash,''), COALESCE(a.recipe_hash,''), COALESCE(a.path,''), COALESCE(a.sha256,'') FROM run_item i LEFT JOIN artifact a ON a.id=i.artifact_id WHERE i.run_id=$1 AND i.stage='extract' AND i.item_key=$2`, runID, key).Scan(&state, &itemStage, &itemKey, &itemInput, &itemRecipe, &artifactStage, &artifactKey, &artifactInput, &artifactRecipe, &path, &hash)
	if err != nil {
		return committedExtract{}, fmt.Errorf("load committed extract %q: %w", key, err)
	}
	if state != "done" || itemStage != "extract" || artifactStage != itemStage || itemKey != key || artifactKey != key || !detectorHash(itemInput) || itemInput != artifactInput || !detectorHash(itemRecipe) || itemRecipe != artifactRecipe || itemRecipe != expectedRecipe || !detectorHash(hash) || hash != expectedHash || path == "" {
		return committedExtract{}, fmt.Errorf("invalid committed extract authority for %q", key)
	}
	return committedExtract{Path: path, SHA256: hash, InputHash: itemInput, RecipeHash: itemRecipe}, nil
}

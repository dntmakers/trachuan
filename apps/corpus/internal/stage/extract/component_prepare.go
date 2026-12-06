package extract

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type componentPrepared struct {
	finalHash, closeHash string
	keys                 map[string]*preparedComponent
}

type preparedComponent struct {
	fetchSHA    string
	chosen      bool
	choice      selection
	choiceErr   error
	checked     bool
	mismatch    selection
	mismatchErr error
}

func (p *preparedComponent) selection() (selection, error) {
	if !p.chosen {
		return selection{}, errComponentPlanChanged
	}
	return p.choice, p.choiceErr
}

func entryMismatch(entry *preparedComponent, dir, key string) (selection, error) {
	if entry == nil {
		return frozenMismatch(dir, key)
	}
	if !entry.checked {
		return selection{}, errComponentPlanChanged
	}
	return entry.mismatch, entry.mismatchErr
}

type preparedRead struct {
	key       string
	component componentItem
	hadRow    bool
}

func (s *Stage) PreparePlan(ctx context.Context, env stage.Env, run stage.Run) (any, error) {
	if run.Snapshot.ExtractRecordContract != stage.ExtractRecordComponentsV2 {
		return nil, nil
	}
	prepared, reads, err := s.readPreparedPlan(ctx, env, run)
	if err != nil {
		return nil, err
	}
	for _, read := range reads {
		entry, prepareErr := s.prepareComponent(ctx, env, run, read)
		if prepareErr != nil {
			return nil, prepareErr
		}
		prepared.keys[read.key] = entry
	}
	return prepared, nil
}

func (s *Stage) readPreparedPlan(ctx context.Context, env stage.Env, run stage.Run) (*componentPrepared, []preparedRead, error) {
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, fmt.Errorf("begin component plan preparation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	authority, err := componentRunAuthority(ctx, q, run)
	if err != nil {
		return nil, nil, err
	}
	ordered, err := s.componentPlanKeys(run, authority)
	if err != nil {
		return nil, nil, err
	}
	var reads []preparedRead
	for _, key := range ordered {
		component, itemErr := authority.Item(key)
		if itemErr != nil {
			return nil, nil, itemErr
		}
		if component.Action != "present" {
			continue
		}
		_, rowErr := q.GetRunOCRSelection(ctx, store.GetRunOCRSelectionParams{RunID: run.ID, ItemKey: key})
		if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
			return nil, nil, fmt.Errorf("read OCR selection: %w", rowErr)
		}
		reads = append(reads, preparedRead{key: key, component: component, hadRow: rowErr == nil})
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("commit component plan preparation: %w", err)
	}
	return &componentPrepared{finalHash: authority.FinalHash, closeHash: authority.CloseHash, keys: make(map[string]*preparedComponent)}, reads, nil
}

func (s *Stage) prepareComponent(ctx context.Context, env stage.Env, run stage.Run, read preparedRead) (*preparedComponent, error) {
	dir := env.Artifacts.Abs(read.component.Input.Path)
	if _, err := verifiedComponentFetchMembers(ctx, dir, read.component.Input.Sha256, run.Snapshot.ExtractRecordContract); err != nil {
		return nil, err
	}
	entry := &preparedComponent{fetchSHA: read.component.Input.Sha256}
	if !read.hadRow {
		entry.chosen = true
		entry.choice, entry.choiceErr = s.planChoice(ctx, dir, read.key)
	}
	if read.hadRow || (entry.choiceErr == nil && freezesSelection(entry.choice)) {
		entry.checked = true
		entry.mismatch, entry.mismatchErr = frozenMismatch(dir, read.key)
	}
	return entry, nil
}

func freezesSelection(selected selection) bool {
	return selected.consulted || selected.gap == "text_number_mismatch" || (selected.source == "source_tree" && selected.gap == "tree_headings_only")
}

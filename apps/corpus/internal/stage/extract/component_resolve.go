package extract

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
	"github.com/jackc/pgx/v5"
)

func (s *Stage) resolveComponentSelection(ctx context.Context, env stage.Env, run stage.Run, key string, input store.GetExtractInputRow, members map[string]string) (selection, []vbpl.Node, []byte, string, error) {
	dir := env.Artifacts.Abs(input.Path)
	row, err := store.New(env.DB).GetRunOCRSelection(ctx, store.GetRunOCRSelectionParams{RunID: run.ID, ItemKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		selected, nodes, chooseErr := choose(ctx, dir, key)
		if chooseErr != nil {
			return selection{}, nil, nil, "", fmt.Errorf("read frozen component selection: %w", chooseErr)
		}
		if selected.consulted {
			return selection{}, nil, nil, "", fmt.Errorf("missing frozen OCR selection")
		}
		return selected, nodes, nil, observationInputHash(input.Sha256, selected), nil
	}
	if err != nil {
		return selection{}, nil, nil, "", fmt.Errorf("read OCR selection: %w", err)
	}
	initial, err := selectionFromRowV1(row, input.Sha256)
	if err != nil {
		return selection{}, nil, nil, "", fmt.Errorf("read frozen component selection: %w", err)
	}
	bodyHash := observationInputHash(input.Sha256, initial)
	selected, nodes, data, err := s.verifyFrozenAuthority(ctx, dir, key, input.Sha256, bodyHash, row, members)
	if err != nil {
		return selection{}, nil, nil, "", err
	}
	if observationInputHash(input.Sha256, selected) != bodyHash {
		return selection{}, nil, nil, "", stage.Retryable(fmt.Errorf("text selection changed for %q", key))
	}
	return selected, nodes, data, bodyHash, nil
}

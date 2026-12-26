//go:build frameworksproof

package proof

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

const poolBodyBlocksQuery = `SELECT EXISTS (SELECT 1 FROM control_text t WHERE to_jsonb(t)->>'body_blocks' IS NOT NULL)`

func readPoolBodyBlocks(ctx context.Context, tx pgx.Tx) (bool, error) {
	var stored bool
	if err := tx.QueryRow(ctx, poolBodyBlocksQuery).Scan(&stored); err != nil {
		return false, fmt.Errorf("read pool body blocks: %w", err)
	}
	return stored, nil
}

func compareBaseBodyBlocks(f *Frozen, rows ...PoolRow) PoolCode {
	base := map[string]bool{f.Baseline.Active.Rel: true}
	for _, pool := range f.Pools {
		if pool.Name == "base" {
			base[pool.Baseline.Rel], base[pool.Trial.Rel] = true, true
		}
	}
	for _, row := range rows {
		if base[row.Release] && row.Snapshot.BodyBlocks {
			return PoolControl
		}
	}
	return ""
}

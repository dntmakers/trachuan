//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
)

const (
	nullBlocksSchema = 2

	poolBodyBlocksQuery = `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='control_text' AND column_name='body_blocks'),
 EXISTS (SELECT 1 FROM control_text t WHERE to_jsonb(t)->'body_blocks' <> 'null'::jsonb)`
)

func readPoolBodyBlocks(ctx context.Context, tx pgx.Tx, schemaVersion int) (bool, error) {
	var column, stored bool
	if err := tx.QueryRow(ctx, poolBodyBlocksQuery).Scan(&column, &stored); err != nil {
		return false, fmt.Errorf("read pool body blocks: %w", err)
	}
	if column != (schemaVersion != nullBlocksSchema) {
		return false, errors.New("body blocks column differs from the release schema")
	}
	return stored, nil
}

func validPoolRecipes(s PoolSnapshot) bool {
	schemaVersion := steprecipe.ReleaseSchema(s.ParseVersion)
	return schemaVersion != 0 && schemaVersion == s.SchemaVersion && (!s.BodyBlocks || schemaVersion != nullBlocksSchema)
}

func samePoolRecipes(old, next PoolSnapshot) bool {
	return old.SchemaVersion == next.SchemaVersion && old.ParseVersion == next.ParseVersion
}

func readWithNullBlocks(f *Frozen, edge poolEdge, old, next PoolSnapshot) PoolSnapshot {
	if edge.old != f.Baseline.Active.Rel || old.SchemaVersion != nullBlocksSchema || next.BodyBlocks {
		return old
	}
	old.SchemaVersion, old.ParseVersion = next.SchemaVersion, next.ParseVersion
	return old
}

package retrieval

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const relationLaneSQL = `CASE WHEN 'reviewed'=ANY(string_to_array(method,',')) THEN 0 ELSE 1 END`

const relationOrderSQL = `SELECT source_key,lane,ordinal FROM (SELECT source_key,` + relationLaneSQL + ` AS lane,ordinal FROM relation) r
 GROUP BY source_key,lane,ordinal HAVING count(*)>1 ORDER BY source_key COLLATE "C",lane,ordinal LIMIT 1`

var errDuplicateRelationOrder = errors.New("invalid release metadata: duplicate relation order key")

func validateRelationOrder(ctx context.Context, db *pgxpool.Pool) error {
	var key string
	var lane, ordinal int
	err := db.QueryRow(ctx, relationOrderSQL).Scan(&key, &lane, &ordinal)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return databaseFailure("validate relation order failed", err)
	}
	return fmt.Errorf("%w (%q, %d, %d)", errDuplicateRelationOrder, key, lane, ordinal)
}

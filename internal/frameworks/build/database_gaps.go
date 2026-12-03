package build

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func loadGaps(ctx context.Context, tx pgx.Tx, d databaseInputs, ids databaseIDs) error {
	access := map[string]string{}
	for _, v := range d.versions {
		access[versionKey(v.Code, v.Version)] = v.Access
	}
	for _, gap := range d.gaps {
		key := versionKey(gap.Code, gap.Version)
		version, err := requiredID(ids.versions, key)
		if err != nil {
			return err
		}
		class, blocks, err := classifyGap(gap.Kind, access[key])
		if err != nil {
			return err
		}
		detail, err := gapDetail(gap)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO quality_gap(kind,class,version_id,subject,detail,blocks) VALUES($1,$2,$3,$4,$5,$6)`, gap.Kind, class, version, gapSubject(gap), detail, blocks); err != nil {
			return hide("load quality gap", err)
		}
	}
	return nil
}

func ReadEvaluationGaps(ctx context.Context, conn *pgx.Conn) ([]GapTotal, error) {
	rows, err := conn.Query(ctx, `SELECT kind,class,blocks,sum(split_part(detail,':',1)::bigint) FROM quality_gap GROUP BY kind,class,blocks ORDER BY kind,class,blocks`)
	if err != nil {
		return nil, hide("read evaluation gap totals", err)
	}
	defer rows.Close()
	totals := []GapTotal{}
	for rows.Next() {
		var total GapTotal
		if err = rows.Scan(&total.Kind, &total.Class, &total.Blocks, &total.Count); err != nil {
			return nil, hide("read evaluation gap totals", err)
		}
		totals = append(totals, total)
	}
	if err = rows.Err(); err != nil {
		return nil, hide("read evaluation gap totals", err)
	}
	return totals, nil
}

package build

import (
	"context"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/jackc/pgx/v5"
)

func loadControls(ctx context.Context, tx pgx.Tx, d databaseInputs, ids *databaseIDs) error {
	marked, err := marksControls(d.steps["parse"].Recipe.Version)
	if err != nil {
		return err
	}
	for i, c := range d.controls {
		key := relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}
		if _, ok := ids.controls[key]; ok {
			return fmt.Errorf("duplicate control identity")
		}
		ids.controls[key] = int64(i + 1)
	}
	for _, c := range d.controls {
		version, err := requiredID(ids.versions, versionKey(c.Code, c.Version))
		if err != nil {
			return err
		}
		id := ids.controls[relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}]
		title := servedControlTitle(c)
		_, err = tx.Exec(ctx, `INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, version, c.Ordinal+1, c.Citation, c.CitationNorm, c.Kind, title, c.Status)
		if err != nil {
			return hide("load control", err)
		}
		notes, tables := c.Notes, c.Tables
		if notes == nil {
			notes = []string{}
		}
		if tables == nil {
			tables = []string{}
		}
		text, values := `INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES($1,$2,$3,$4,$5)`, []any{id, c.TitleOriginal, c.Body, notes, tables}
		if marked {
			blocks, blocksErr := bodyBlocksValue(c)
			if blocksErr != nil {
				return blocksErr
			}
			text, values = `INSERT INTO control_text(control_id,title_original,body,notes,tables,body_blocks) VALUES($1,$2,$3,$4,$5,$6)`, append(values, blocks)
		}
		if _, err = tx.Exec(ctx, text, values...); err != nil {
			return hide("load control text", err)
		}
	}
	for _, c := range d.controls {
		lineage, err := resolveControlLineage(c, d.versions, ids.controls)
		if err != nil {
			return err
		}
		var parentID, supersedesID, amendsID any
		if lineage.parent != nil {
			parentID = ids.controls[*lineage.parent]
		}
		if lineage.supersedes != nil {
			supersedesID = ids.controls[*lineage.supersedes]
		}
		if lineage.amends != nil {
			amendsID = ids.controls[*lineage.amends]
		}
		id := ids.controls[relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}]
		if _, err := tx.Exec(ctx, `UPDATE control SET parent_id=$2,supersedes_id=$3,amends_id=$4 WHERE id=$1`, id, parentID, supersedesID, amendsID); err != nil {
			return hide("load control lineage", err)
		}
	}
	return nil
}

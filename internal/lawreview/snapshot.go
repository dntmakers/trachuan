package lawreview

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
)

const snapshotReleaseSQL = `SELECT count(*) OVER (),country=$1 AND rel=$2 AND schema_version=$3,dense_recipe::text,chunk_recipe::text,lexical_recipe::text,retrieval_recipe::text FROM (SELECT * FROM public.release LIMIT 2) AS bounded_release`

func snapshot(ctx context.Context, conn *pgx.Conn, release Release, links []knowledge.ControlLawLink, toc string) (map[string]Document, error) {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin law snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = checkRestoredCatalog(ctx, tx, release.Extensions, toc); err != nil {
		return nil, fmt.Errorf("check restored catalog: %w", err)
	}
	var total int64
	var identity bool
	var dense, chunk, lexical, recipe []byte
	err = tx.QueryRow(ctx, snapshotReleaseSQL, release.Country, release.Rel, release.SchemaVersion).Scan(&total, &identity, &dense, &chunk, &lexical, &recipe)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("restored release identity mismatch")
	}
	if err != nil {
		return nil, fmt.Errorf("read restored release identity: %w", err)
	}
	if total != 1 || !identity || !exactjson.EqualJSON(dense, release.Recipes.Dense) ||
		!exactjson.EqualJSON(chunk, release.Recipes.Chunk) || !exactjson.EqualJSON(lexical, release.Recipes.Lexical) ||
		!exactjson.EqualJSON(recipe, release.Recipes.Retrieval) {
		return nil, fmt.Errorf("restored release identity mismatch")
	}
	documents := make(map[string]Document)
	for _, link := range links {
		if _, ok := documents[link.TargetKey]; ok {
			continue
		}
		doc, readErr := readDocument(ctx, tx, release.Country, link.TargetKey)
		if readErr != nil {
			return nil, readErr
		}
		documents[link.TargetKey] = doc
	}
	for _, link := range links {
		doc := documents[link.TargetKey]
		if doc.Projections == nil {
			doc.Projections = make(map[string]Projection)
		}
		if _, ok := doc.Projections[link.TargetAnchor]; !ok {
			for _, node := range doc.Nodes {
				if node.Identity.Anchor == link.TargetAnchor {
					text, gaps := retrieval.OwnText(doc.Nodes, node)
					doc.Projections[link.TargetAnchor] = Projection{Text: text, Ambiguous: len(gaps) != 0}
					break
				}
			}
		}
		documents[link.TargetKey] = doc
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit law snapshot: %w", err)
	}
	return documents, nil
}

func readDocument(ctx context.Context, tx pgx.Tx, country, key string) (Document, error) {
	var doc Document
	var id int64
	err := tx.QueryRow(ctx, `SELECT id,number_norm,text_source,text_complete,status_class,status_basis,is_current,validity_conflict,eff_from,eff_to,EXISTS (SELECT 1 FROM public.coverage_gap WHERE stage='build' AND kind='baseline_served' AND item_key=$1) FROM public.document WHERE key=$1`, key).Scan(&id, &doc.NumberNorm, &doc.TextSource, &doc.TextComplete, &doc.StatusClass, &doc.StatusBasis, &doc.IsCurrent, &doc.ValidityConflict, &doc.EffectiveFrom, &doc.EffectiveTo, &doc.Baseline)
	if errors.Is(err, pgx.ErrNoRows) {
		return doc, nil
	}
	if err != nil {
		return doc, fmt.Errorf("read law document %s: %w", key, err)
	}
	doc.Present = true
	rows, err := tx.Query(ctx, `SELECT id,parent_id,kind,label,heading,ordinal,preorder,text,anchor,node_id,locator FROM public.provision WHERE document_id=$1 ORDER BY preorder`, id)
	if err != nil {
		return doc, fmt.Errorf("read law provisions %s: %w", key, err)
	}
	defer rows.Close()
	for rows.Next() {
		p := retrieval.Provision{Identity: retrieval.Identity{Country: country, DocumentKey: key}}
		if err = rows.Scan(&p.ID, &p.ParentID, &p.Kind, &p.Label, &p.Heading, &p.Ordinal, &p.Preorder, &p.Text, &p.Identity.Anchor, &p.NodeID, &p.Locator); err != nil {
			return doc, fmt.Errorf("scan law provision: %w", err)
		}
		doc.Nodes = append(doc.Nodes, p)
	}
	if err = rows.Err(); err != nil {
		return doc, fmt.Errorf("read law provisions: %w", err)
	}
	return doc, nil
}

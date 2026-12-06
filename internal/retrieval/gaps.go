package retrieval

import (
	"context"
	"errors"
)

const GapPageSize = 200

func gapNodeQuery() string {
	return effectiveNodesCTE(`SELECT p.id,p.parent_id FROM provision p WHERE EXISTS (SELECT 1 FROM coverage_gap g WHERE g.document_id=p.document_id AND g.id>$1 AND ($2='' OR g.kind=$2))`) + `, matched_documents AS MATERIALIZED (
 SELECT DISTINCT p.document_id FROM effective e JOIN LATERAL (SELECT document_id FROM provision WHERE id=e.origin OFFSET 0) p ON true WHERE e.code=ANY($4::text[])
 ), matching_ids AS (
 SELECT g.id FROM taxonomy_node n JOIN coverage_gap g ON g.node_id=n.id WHERE n.code=ANY($4::text[]) AND g.id>$1 AND ($2='' OR g.kind=$2)
 UNION SELECT g.id FROM matched_documents d JOIN coverage_gap g ON g.document_id=d.document_id WHERE g.id>$1 AND ($2='' OR g.kind=$2)
 ) SELECT g.id,g.kind,COALESCE(g.document_key,''),g.message FROM matching_ids m JOIN coverage_gap g ON g.id=m.id ORDER BY g.id LIMIT $3`
}

func (e *Engine) Gaps(ctx context.Context, kind, node string, after int64, limit int) ([]Gap, int64, error) {
	if after < 0 || limit < 0 || limit > GapPageSize {
		return nil, 0, errors.New("invalid gap pagination")
	}
	if node != "" && !validTaxonomyCode(node) {
		return nil, 0, ErrInvalidRequest
	}
	if limit == 0 {
		limit = GapPageSize
	}
	ctx, cancel := context.WithTimeout(ctx, e.deadline())
	defer cancel()
	tx, err := e.metadataTx(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	query := `SELECT id,kind,COALESCE(document_key,''),message FROM coverage_gap WHERE id>$1 AND ($2='' OR kind=$2) ORDER BY id LIMIT $3`
	args := []any{after, kind, limit + 1}
	if node != "" {
		var refs map[string]NodeRef
		refs, err = e.loadNodeIndex(ctx, tx, []string{node})
		if err != nil {
			return nil, 0, err
		}
		if _, ok := refs[node]; !ok {
			return nil, 0, ErrInvalidRequest
		}
		var descendants []string
		for code := range e.taxonomyAllAncestors {
			if nodeInSubtree(e.taxonomyAllAncestors, code, node) {
				descendants = append(descendants, code)
			}
		}
		query = gapNodeQuery()
		args = append(args, descendants)
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, databaseFailure("query gaps", err)
	}
	page := make([]Gap, 0, limit)
	var last, next int64
	for rows.Next() {
		var id int64
		var gap Gap
		if err = rows.Scan(&id, &gap.Kind, &gap.DocumentKey, &gap.Message); err != nil {
			rows.Close()
			return nil, 0, databaseFailure("scan gap", err)
		}
		if len(page) == limit {
			next = last
			break
		}
		page = append(page, gap)
		last = id
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, databaseFailure("read gaps", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, 0, databaseFailure("commit gaps", err)
	}
	return page, next, nil
}

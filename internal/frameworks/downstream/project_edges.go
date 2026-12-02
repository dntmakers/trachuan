package downstream

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func projectEdges(ctx context.Context, tx pgx.Tx) ([]EdgeRecord, map[int64]int, error) {
	rows, err := tx.Query(ctx, edgesSQL)
	if err != nil {
		return nil, nil, fmt.Errorf("query edges: %w", err)
	}
	defer rows.Close()

	var edges []EdgeRecord
	edgeIndex := map[int64]int{}
	for rows.Next() {
		var id int64
		var kind, fromCode, fromVer, fromCit, relation, source string
		var toCode, toVer, toCit, lawCountry, lawDocKey, lawAnchor *string
		var resolved bool
		if scanErr := rows.Scan(
			&id, &kind,
			&fromCode, &fromVer, &fromCit,
			&toCode, &toVer, &toCit,
			&lawCountry, &lawDocKey, &lawAnchor,
			&relation, &source, &resolved,
		); scanErr != nil {
			return nil, nil, fmt.Errorf("scan edge: %w", scanErr)
		}
		var target EdgeTarget
		switch kind {
		case EdgeWithinVersion, EdgeCrossVersion:
			if toCode == nil || toVer == nil || toCit == nil || lawCountry != nil || lawDocKey != nil || lawAnchor != nil {
				return nil, nil, fmt.Errorf("invalid control edge target shape")
			}
			target = EdgeTarget{Control: &ControlKey{Code: *toCode, Version: *toVer, Citation: *toCit}}
		case EdgeControlLaw:
			if toCode != nil || toVer != nil || toCit != nil || lawCountry == nil || lawDocKey == nil || lawAnchor == nil {
				return nil, nil, fmt.Errorf("invalid law edge target shape")
			}
			target = EdgeTarget{Law: &LawKey{Country: *lawCountry, Key: *lawDocKey, Anchor: *lawAnchor}}
		default:
			return nil, nil, fmt.Errorf("unknown edge kind %q", kind)
		}
		edgeIndex[id] = len(edges)
		edges = append(edges, EdgeRecord{
			EdgeKind: kind,
			From:     ControlKey{Code: fromCode, Version: fromVer, Citation: fromCit},
			To:       target,
			Relation: relation,
			Source:   source,
			Resolved: resolved,
		})
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, nil, fmt.Errorf("read edge rows: %w", rowsErr)
	}
	return edges, edgeIndex, nil
}

func attachFreeEdgeEvidence(ctx context.Context, tx pgx.Tx, edges []EdgeRecord, edgeIndex map[int64]int, versionAccess map[VersionKey]string) error {
	rows, err := tx.Query(ctx, freeEdgeEvidenceSQL)
	if err != nil {
		return fmt.Errorf("query free edge evidence: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		var evidence string
		if scanErr := rows.Scan(&id, &evidence); scanErr != nil {
			return fmt.Errorf("scan free edge evidence: %w", scanErr)
		}
		idx, ok := edgeIndex[id]
		if !ok {
			return fmt.Errorf("unexpected free edge evidence row")
		}
		edge := &edges[idx]
		if edge.EdgeKind == EdgeControlLaw || edge.To.Control == nil {
			return fmt.Errorf("free evidence query returned non-control edge")
		}
		fromAccess := versionAccess[VersionKey{Code: edge.From.Code, Version: edge.From.Version}]
		toAccess := versionAccess[VersionKey{Code: edge.To.Control.Code, Version: edge.To.Control.Version}]
		if fromAccess != AccessFree || toAccess != AccessFree {
			return fmt.Errorf("free evidence query returned non-free endpoint")
		}
		ev := evidence
		edge.Evidence = &ev
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("read free edge evidence rows: %w", rowsErr)
	}
	return nil
}

func attachLawEdgeEvidence(ctx context.Context, tx pgx.Tx, edges []EdgeRecord, edgeIndex map[int64]int) error {
	rows, err := tx.Query(ctx, lawEdgeEvidenceSQL)
	if err != nil {
		return fmt.Errorf("query law edge evidence: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		var evidence string
		if scanErr := rows.Scan(&id, &evidence); scanErr != nil {
			return fmt.Errorf("scan law edge evidence: %w", scanErr)
		}
		idx, ok := edgeIndex[id]
		if !ok {
			return fmt.Errorf("unexpected law edge evidence row")
		}
		edge := &edges[idx]
		if edge.EdgeKind != EdgeControlLaw {
			return fmt.Errorf("law evidence query returned non-law edge")
		}
		ev := evidence
		edge.Evidence = &ev
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("read law edge evidence rows: %w", rowsErr)
	}
	return nil
}

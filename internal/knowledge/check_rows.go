package knowledge

import (
	"context"
	"fmt"
)

func (c *checker) loadRows(ctx context.Context, claims []Claim) error {
	seen := map[int64]bool{}
	ids := []int64{}
	for _, claim := range claims {
		if d, ok := c.documents[claim.ActingKey]; ok && !seen[d.ID] {
			seen[d.ID] = true
			ids = append(ids, d.ID)
		}
	}
	rows, err := c.reader.RelationRows(ctx, ids)
	if err != nil {
		return fmt.Errorf("read knowledge relation rows: %w", err)
	}
	for _, row := range rows {
		if row.Method == MethodReviewed {
			continue
		}
		if row.SourceProvisionID != nil && row.TargetNodeID != nil {
			key := effectRowKey{*row.SourceProvisionID, row.TargetDocumentID, *row.TargetNodeID}
			c.effectRows[key] = append(c.effectRows[key], row.Kind)
		}
		if row.SourceProvisionID == nil && row.TargetProvisionID == nil {
			key := [2]int64{row.SourceDocumentID, row.TargetDocumentID}
			c.documentRows[key] = append(c.documentRows[key], row.Kind)
		}
	}
	return nil
}

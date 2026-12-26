package serve

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"
)

const readTextSQL = `SELECT t.title_original,t.body,t.notes,t.tables,` + ocrSourceSQL + ` FROM control_text t JOIN control c ON c.id=t.control_id
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=$2`

func (e *Engine) readSequence(ctx context.Context, tx pgx.Tx, cursor continuation, p projection) ([]ReadUnit, string, error) {
	h, _ := parseHandle(cursor.Handle)
	v, exists := e.versionFor(h)
	if !exists {
		return nil, "not_found", nil
	}
	controls := e.partitions[v.id].controls
	var target *control
	if h.citation != "" {
		target = e.partitions[v.id].citations[h.citation]
		if target == nil {
			return nil, "not_found", nil
		}
	}
	var units []ReadUnit
	if target == nil {
		info := v.info
		info.Readable = p.allowed[v.id]
		units = append(units, ReadUnit{Kind: "head", Version: &info})
	} else {
		units = append(units, ReadUnit{Kind: "head", Head: e.controlHead(v, target, p.allowed[v.id])})
		if p.allowed[v.id] {
			var title, body string
			var notes, tables []string
			var source *string
			if tx.QueryRow(ctx, readTextSQL, p.readable, target.id).Scan(&title, &body, &notes, &tables, &source) != nil {
				return nil, "", ErrUnavailable
			}
			label := ""
			if source != nil {
				label = *source
			}
			units = append(units, textUnits(title, body, notes, tables, label)...)
		}
		rows, mappingErr := e.loadMappingRows(ctx, tx, MappingsRequest{Handle: h.String()}, nil, 0)
		if mappingErr != nil {
			return nil, "", mappingErr
		}
		if mappingErr = e.mappingEvidence(ctx, tx, rows, p); mappingErr != nil {
			return nil, "", mappingErr
		}
		for _, row := range rows {
			edge := row.value
			units = append(units, ReadUnit{Kind: "mapping", Edge: &edge})
		}
	}
	var children []*control
	for _, c := range controls {
		if (target == nil && c.parent == nil) || (target != nil && c.parent != nil && *c.parent == target.id) {
			children = append(children, c)
		}
	}
	sort.Slice(children, func(i, j int) bool { return e.less(children[i], children[j]) })
	for _, child := range children {
		entry := child.outline()
		units = append(units, ReadUnit{Kind: "outline", Outline: &entry})
	}
	return units, "", nil
}

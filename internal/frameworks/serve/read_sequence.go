package serve

import (
	"context"
	"sort"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/jackc/pgx/v5"
)

const (
	readTextColumns = `SELECT s.fits,CASE WHEN s.fits THEN t.title_original ELSE '' END,CASE WHEN s.fits THEN t.body ELSE '' END,
 CASE WHEN s.fits THEN t.notes ELSE '{}' END,CASE WHEN s.fits THEN t.tables ELSE '{}' END,` + ocrSourceSQL
	readTextFrom = ` FROM control_text t JOIN control c ON c.id=t.control_id
 CROSS JOIN LATERAL (SELECT ` + schema.ControlTextSizeSQL + `<=$3 AS fits OFFSET 0) s
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=$2`
	readTextSQL       = readTextColumns + readTextFrom
	readMarkedTextSQL = readTextColumns + `,CASE WHEN octet_length(t.body_blocks::text)>$4 THEN '' ELSE t.body_blocks::text END` + readTextFrom
)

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
			var fits bool
			var title, body string
			var notes, tables []string
			var source *string
			var blocks []byte
			sql, args, dest := readTextSQL, []any{p.readable, target.id, parse.MaxControlTextBytes}, []any{&fits, &title, &body, &notes, &tables, &source}
			if e.bodyBlocks {
				sql, args, dest = readMarkedTextSQL, append(args, parse.MaxTextBlockBytes), append(dest, &blocks)
			}
			if tx.QueryRow(ctx, sql, args...).Scan(dest...) != nil {
				return nil, "", ErrUnavailable
			}
			if !fits {
				return units, textUnavailable, nil
			}
			if blocks != nil {
				if _, blocksErr := parse.DecodeTextBlocks(blocks, body); blocksErr != nil {
					return units, textUnavailable, nil
				}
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

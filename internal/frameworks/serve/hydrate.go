package serve

import (
	"context"
	"maps"
	"slices"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
)

func (e *Engine) hydrate(ctx context.Context, tx pgx.Tx, page []ranked, controls map[int64]*control, p projection) ([]Hit, map[string]Framework, error) {
	versions := map[int64]version{}
	for _, v := range e.versions {
		versions[v.id] = v
	}
	frameworks := map[string]Framework{}
	hits := make([]Hit, 0, len(page))
	var readableIDs, chunkIDs, lookupIDs []int64
	for _, r := range page {
		c := controls[r.controlID]
		v := versions[c.versionID]
		info := v.info
		info.Readable = p.allowed[v.id]
		frameworks[v.handle] = info
		hit := Hit{Handle: controlHandle(v, c), Citation: c.citation, Kind: c.kind, Title: c.title, Status: c.status, Path: slices.Clone(c.path), Mappings: c.mappings, TextWithheld: !info.Readable}
		if r.lookup {
			value := true
			hit.Lookup = &value
		} else {
			value := r.score
			hit.Score = &value
		}
		if info.Readable {
			if r.lookup {
				lookupIDs = append(lookupIDs, c.id)
			} else {
				readableIDs = append(readableIDs, c.id)
				chunkIDs = append(chunkIDs, r.chunkID)
			}
		}
		hits = append(hits, hit)
	}
	texts := map[int64]controlText{}
	for _, group := range []struct{ ids, chunks []int64 }{{lookupIDs, nil}, {readableIDs, chunkIDs}} {
		if len(group.ids) == 0 {
			continue
		}
		loaded, err := hydrateText(ctx, tx, p.readable, group.ids, group.chunks, group.chunks == nil)
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(texts, loaded)
	}
	for i, r := range page {
		c := controls[r.controlID]
		if !p.allowed[c.versionID] {
			continue
		}
		text, ok := texts[c.id]
		if !ok {
			return nil, nil, ErrUnavailable
		}
		hits[i].TitleOriginal = text.title
		hits[i].Snippet, _ = retrieval.Snippet(retrieval.Hit{Text: text.body, Complete: true}, retrieval.SnippetCap)
		labelHit(&hits[i], text.source)
	}
	return hits, frameworks, nil
}

func controlHandle(v version, c *control) string {
	return v.handle + "#" + encodeCitation(c.citation)
}

func labelHit(hit *Hit, source string) {
	if hit.TitleOriginal != "" || hit.Snippet != "" {
		hit.TextSource = source
	}
}

type controlText struct{ title, body, source string }

const (
	ocrSourceSQL    = `(SELECT s.text_source FROM source_file s WHERE s.version_id=c.version_id AND s.text_source IN ('ocr','ocr_agent_corrected'))`
	controlTextFits = `
 CROSS JOIN LATERAL (SELECT ` + schema.ControlTextSizeSQL + `<=$3 AS fits OFFSET 0) s`
)

func hydrateText(ctx context.Context, tx pgx.Tx, readable, controls, chunks []int64, lookup bool) (map[int64]controlText, error) {
	sql := `SELECT t.control_id,CASE WHEN s.fits AND octet_length(b.content)<=$3 THEN t.title_original ELSE '' END,CASE WHEN s.fits AND octet_length(b.content)<=$3 THEN b.content ELSE '' END,` + ocrSourceSQL + ` FROM control_text t
 JOIN control c ON c.id=t.control_id JOIN body_chunk b ON b.control_id=c.id AND b.version_id=c.version_id` + controlTextFits + `
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=ANY($2::bigint[]) AND b.id=ANY($4::bigint[])`
	args := []any{readable, controls, parse.MaxControlTextBytes, chunks}
	if lookup {
		sql = `SELECT t.control_id,CASE WHEN s.fits THEN t.title_original ELSE '' END,CASE WHEN s.fits THEN t.body ELSE '' END,` + ocrSourceSQL + ` FROM control_text t JOIN control c ON c.id=t.control_id` + controlTextFits + `
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=ANY($2::bigint[])`
		args = args[:3]
	}
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	result := map[int64]controlText{}
	for rows.Next() {
		var id int64
		var text controlText
		var source *string
		if rows.Scan(&id, &text.title, &text.body, &source) != nil {
			return nil, ErrUnavailable
		}
		if source != nil {
			text.source = *source
		}
		result[id] = text
	}
	if rows.Err() != nil {
		return nil, ErrUnavailable
	}
	return result, nil
}

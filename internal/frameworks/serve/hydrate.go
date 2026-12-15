package serve

import (
	"context"
	"slices"

	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
)

func (e *Engine) hydrate(ctx context.Context, tx pgx.Tx, page []ranked, controls map[int64]*control, p projection, lookups int) ([]Hit, map[string]Framework, error) {
	versions := map[int64]version{}
	for _, v := range e.versions {
		versions[v.id] = v
	}
	frameworks := map[string]Framework{}
	hits := make([]Hit, 0, len(page))
	lookupIDs, readableIDs, chunkIDs := []int64{}, []int64{}, []int64{}
	for i, r := range page {
		c := controls[r.controlID]
		v := versions[c.versionID]
		info := v.info
		info.Readable = p.allowed[v.id]
		frameworks[v.handle] = info
		hit := Hit{Handle: v.handle + "#" + encodeCitation(c.citation), Citation: c.citation, Kind: c.kind, Title: c.title, Status: c.status, Path: slices.Clone(c.path), Mappings: c.mappings, TextWithheld: !info.Readable}
		if i < lookups {
			value := true
			hit.Lookup = &value
		} else {
			value := r.score
			hit.Score = &value
		}
		if info.Readable && i < lookups {
			lookupIDs = append(lookupIDs, c.id)
		} else if info.Readable {
			readableIDs = append(readableIDs, c.id)
			chunkIDs = append(chunkIDs, r.chunkID)
		}
		hits = append(hits, hit)
	}
	var lookupTexts, texts map[int64]controlText
	var err error
	if len(lookupIDs) > 0 {
		lookupTexts, err = hydrateText(ctx, tx, p.readable, lookupIDs, nil, true)
		if err != nil {
			return nil, nil, err
		}
	}
	if len(readableIDs) > 0 {
		texts, err = hydrateText(ctx, tx, p.readable, readableIDs, chunkIDs, false)
		if err != nil {
			return nil, nil, err
		}
	}
	for i, r := range page {
		c := controls[r.controlID]
		if !p.allowed[c.versionID] {
			continue
		}
		text, ok := texts[c.id]
		if i < lookups {
			text, ok = lookupTexts[c.id]
		}
		if !ok {
			return nil, nil, ErrUnavailable
		}
		hits[i].TitleOriginal = text.title
		hits[i].Snippet, _ = retrieval.Snippet(retrieval.Hit{Text: text.body, Complete: true}, retrieval.SnippetCap)
		labelHit(&hits[i], text.source)
	}
	return hits, frameworks, nil
}

func labelHit(hit *Hit, source string) {
	if hit.TitleOriginal != "" || hit.Snippet != "" {
		hit.TextSource = source
	}
}

type controlText struct{ title, body, source string }

const ocrSourceSQL = `(SELECT s.text_source FROM source_file s WHERE s.version_id=c.version_id AND s.text_source IN ('ocr','ocr_agent_corrected'))`

func hydrateText(ctx context.Context, tx pgx.Tx, readable, controls, chunks []int64, lookup bool) (map[int64]controlText, error) {
	sql := `SELECT t.control_id,t.title_original,b.content,` + ocrSourceSQL + ` FROM control_text t
 JOIN control c ON c.id=t.control_id JOIN body_chunk b ON b.control_id=c.id AND b.version_id=c.version_id
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=ANY($2::bigint[]) AND b.id=ANY($3::bigint[])`
	args := []any{readable, controls, chunks}
	if lookup {
		sql = `SELECT t.control_id,t.title_original,t.body,` + ocrSourceSQL + ` FROM control_text t JOIN control c ON c.id=t.control_id
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=ANY($2::bigint[])`
		args = args[:2]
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

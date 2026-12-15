package serve

import (
	"context"

	"danny.vn/trachuan/internal/retrieval/lexical"
)

const bodyChunksSQL = `SELECT id,version_id,control_id,ordinal,token_count FROM body_chunk`
const publicChunksSQL = `SELECT id,version_id,control_id,0,token_count FROM public_chunk`
const bodyPostingsSQL = `SELECT version_id,chunk_id,token,tf FROM body_posting ORDER BY version_id`
const publicPostingsSQL = `SELECT p.version_id,p.chunk_id,p.token,p.tf,f.df FROM public_posting p
 JOIN (SELECT token,count(*) AS df FROM public_posting GROUP BY token) f USING (token)
 ORDER BY p.version_id`

func (p *partition) index(public bool) *indexPartition {
	if public {
		return &p.public
	}
	return &p.body
}

func (e *Engine) loadIndex(ctx context.Context, public bool) error {
	totals, err := e.loadIndexChunks(ctx, public)
	if err != nil {
		return err
	}
	sql := bodyPostingsSQL
	if public {
		sql = publicPostingsSQL
	}
	rows, err := e.db.Query(ctx, sql)
	if err != nil {
		return ErrUnavailable
	}
	defer rows.Close()
	var batch postingBatch
	var versionID, id, df, remaining int64
	var tf int
	fields := []any{&versionID, &id, nil, &tf}
	if public {
		fields = append(fields, &df)
	}
	remaining = totals.N
	for rows.Next() {
		if ctx.Err() != nil || rows.Scan(fields...) != nil || tf <= 0 {
			return ErrUnavailable
		}
		if batch.index == nil || batch.versionID != versionID {
			if batch.index != nil {
				if versionID < batch.versionID || batch.finish(ctx, e) != nil {
					return ErrUnavailable
				}
			}
			part := e.partitions[versionID]
			if part == nil {
				return ErrUnavailable
			}
			batch = postingBatch{versionID: versionID, index: part.index(public)}
			if err := batch.start(e, public, totals); err != nil {
				return err
			}
			remaining -= int64(len(batch.index.chunks))
		}
		if err := batch.add(e, id, rows.RawValues()[2], tf, df); err != nil {
			return err
		}
	}
	if rows.Err() != nil || remaining != 0 || ctx.Err() != nil {
		return ErrUnavailable
	}
	if batch.index != nil {
		return batch.finish(ctx, e)
	}
	return nil
}

func (e *Engine) loadIndexChunks(ctx context.Context, public bool) (lexical.Stats, error) {
	sql := bodyChunksSQL
	if public {
		sql = publicChunksSQL
	}
	var totals lexical.Stats
	rows, err := e.db.Query(ctx, sql)
	if err != nil {
		return totals, ErrUnavailable
	}
	defer rows.Close()
	var id, versionID int64
	var chunk indexChunk
	for rows.Next() {
		if ctx.Err() != nil || rows.Scan(&id, &versionID, &chunk.controlID, &chunk.ordinal, &chunk.length) != nil || chunk.length <= 0 {
			return totals, ErrUnavailable
		}
		part := e.partitions[versionID]
		if part == nil || part.controls[chunk.controlID] == nil {
			return totals, ErrUnavailable
		}
		if err := e.reservePartitionMemory(160); err != nil {
			return totals, err
		}
		index := part.index(public)
		if index.chunks == nil {
			index.chunks = make(map[int64]indexChunk)
		}
		index.chunks[id] = chunk
		totals.N++
		totals.TotalTokens += int64(chunk.length)
	}
	if rows.Err() != nil || ctx.Err() != nil {
		return totals, ErrUnavailable
	}
	if totals.N > 0 {
		totals.AvgDL = float64(totals.TotalTokens) / float64(totals.N)
	}
	return totals, nil
}

type postingBatch struct {
	versionID     int64
	index         *indexPartition
	counts        map[int64]map[string]int
	shared, local lexical.Stats
	scratchBytes  int64
	maxTerms      int
}

func (b *postingBatch) reserve(e *Engine, bytes int64) error {
	if err := e.reservePartitionMemory(bytes); err != nil {
		return err
	}
	b.scratchBytes += bytes
	return nil
}

func (b *postingBatch) start(e *Engine, public bool, totals lexical.Stats) error {
	n := len(b.index.chunks)
	if n == 0 || b.reserve(e, 512+256*int64(n)) != nil {
		return ErrUnavailable
	}
	b.counts = make(map[int64]map[string]int, n)
	if public {
		b.shared = totals
		b.shared.DF = make(map[string]int64)
	}
	if !public || e.recipe.Version == 4 {
		b.local.N = int64(n)
		b.local.DF = make(map[string]int64)
		for _, chunk := range b.index.chunks {
			b.local.TotalTokens += int64(chunk.length)
		}
		b.local.AvgDL = float64(b.local.TotalTokens) / float64(n)
	}
	return nil
}

func (b *postingBatch) add(e *Engine, id int64, raw []byte, tf int, df int64) error {
	if _, ok := b.index.chunks[id]; !ok || len(raw) == 0 {
		return ErrUnavailable
	}
	bytes := int64(96 + len(raw))
	if err := b.reserve(e, bytes); err != nil {
		return err
	}
	token := string(raw)
	counts := b.counts[id]
	if counts == nil {
		counts = make(map[string]int)
		b.counts[id] = counts
	}
	if counts[token] != 0 {
		return ErrUnavailable
	}
	counts[token] = tf
	b.maxTerms = max(b.maxTerms, len(counts))
	if b.shared.DF != nil {
		if df <= 0 || df > b.shared.N {
			return ErrUnavailable
		}
		if prev := b.shared.DF[token]; prev == 0 {
			if err := b.reserve(e, bytes); err != nil {
				return err
			}
			b.shared.DF[token] = df
		} else if prev != df {
			return ErrUnavailable
		}
	}
	if b.local.DF != nil {
		if b.local.DF[token] == 0 {
			if err := b.reserve(e, bytes); err != nil {
				return err
			}
		}
		b.local.DF[token]++
	}
	return nil
}

func (b *postingBatch) finish(ctx context.Context, e *Engine) error {
	if len(b.counts) != len(b.index.chunks) || b.reserve(e, 96*int64(b.maxTerms)) != nil {
		return ErrUnavailable
	}
	stats := b.local
	if b.shared.DF != nil {
		stats = b.shared
	}
	dual := b.shared.DF != nil && b.local.DF != nil
	for id, chunk := range b.index.chunks {
		counts := b.counts[id]
		bytes := 16 * int64(len(counts))
		if dual {
			bytes *= 2
		}
		if ctx.Err() != nil || e.reservePartitionMemory(bytes) != nil {
			return ErrUnavailable
		}
		var err error
		chunk.postings, err = encodePostings(ctx, counts, chunk.length, stats, e.lexical)
		if err != nil {
			return err
		}
		if dual {
			chunk.localPostings, err = encodePostings(ctx, counts, chunk.length, b.local, e.lexical)
			if err != nil {
				return err
			}
		}
		b.index.chunks[id] = chunk
	}
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	scratch := b.scratchBytes
	*b = postingBatch{}
	e.partitionBytes -= scratch
	return nil
}

func encodePostings(ctx context.Context, counts map[string]int, length int, stats lexical.Stats, recipe lexical.Recipe) (lexical.Vector, error) {
	total, terms := 0, 0
	for _, tf := range counts {
		if terms%128 == 0 && ctx.Err() != nil {
			return nil, ErrUnavailable
		}
		total += tf
		terms++
	}
	if total != length {
		return nil, ErrUnavailable
	}
	document, err := lexical.DocumentCountsContext(ctx, counts, stats, recipe)
	if err != nil {
		return nil, ErrUnavailable
	}
	return document, nil
}

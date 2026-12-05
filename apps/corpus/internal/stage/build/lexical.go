package build

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
)

func lexicalInput(version int, c chunk.Chunk) (string, error) {
	if version == 1 {
		return c.Content + " " + c.ContextPrefix, nil
	}
	if version != 2 {
		return "", fmt.Errorf("unsupported chunk artifact version %d", version)
	}
	if c.LexicalExclusions == nil {
		return "", fmt.Errorf("missing lexical exclusions")
	}
	content := []rune(c.Content)
	var selected strings.Builder
	previousEnd := 0
	previousStart := -1
	for _, exclusion := range c.LexicalExclusions {
		if exclusion.Start <= previousStart || (previousStart >= 0 && exclusion.Start <= previousEnd) || exclusion.Start < 0 || exclusion.Start >= exclusion.End || exclusion.End > len(content) {
			return "", fmt.Errorf("invalid lexical exclusion")
		}
		if selected.Len() > 0 {
			selected.WriteByte(' ')
		}
		selected.WriteString(string(content[previousEnd:exclusion.Start]))
		previousStart = exclusion.Start
		previousEnd = exclusion.End
	}
	if previousEnd < len(content) {
		if selected.Len() > 0 {
			selected.WriteByte(' ')
		}
		selected.WriteString(string(content[previousEnd:]))
	}
	text := selected.String()
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	return text + " " + c.ContextPrefix, nil
}

func sparseText(v lexical.Vector) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, e := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(int64(e.Index), 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatFloat(float64(e.Value), 'g', -1, 32))
	}
	b.WriteString("}/1048576")
	return b.String()
}

type chunkText struct {
	id   int64
	text string
}
type textIterator struct {
	tx    pgx.Tx
	after int64
	page  []chunkText
	done  bool
}

func (it *textIterator) fill(ctx context.Context) error {
	rows, err := it.tx.Query(ctx, `SELECT id, content || ' ' || context_prefix FROM build_chunk WHERE id > $1 ORDER BY id LIMIT 2000`, it.after)
	if err != nil {
		return fmt.Errorf("query lexical chunks: %w", err)
	}
	defer rows.Close()
	it.page = nil
	for rows.Next() {
		var row chunkText
		if err = rows.Scan(&row.id, &row.text); err != nil {
			return fmt.Errorf("scan lexical chunk: %w", err)
		}
		it.page = append(it.page, row)
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("read lexical chunks: %w", err)
	}
	if len(it.page) == 0 {
		it.done = true
	}
	return nil
}
func (it *textIterator) NextRow(ctx context.Context) (chunkText, bool, error) {
	if len(it.page) == 0 && !it.done {
		if err := it.fill(ctx); err != nil {
			return chunkText{}, false, err
		}
	}
	if len(it.page) == 0 {
		return chunkText{}, false, nil
	}
	row := it.page[0]
	it.page = it.page[1:]
	it.after = row.id
	return row, true, nil
}

func (it *textIterator) Next(ctx context.Context) (string, bool, error) {
	row, ok, err := it.NextRow(ctx)
	return row.text, ok, err
}

type lexicalRowIterator interface {
	NextRow(context.Context) (chunkText, bool, error)
}

type lexicalRowTexts struct {
	rows lexicalRowIterator
}

func (it lexicalRowTexts) Next(ctx context.Context) (string, bool, error) {
	row, ok, err := it.rows.NextRow(ctx)
	return row.text, ok, err
}

type projectedRows struct {
	rows []chunkText
	pos  int
}

func (it *projectedRows) NextRow(ctx context.Context) (chunkText, bool, error) {
	if err := ctx.Err(); err != nil {
		return chunkText{}, false, err
	}
	if it.pos == len(it.rows) {
		return chunkText{}, false, nil
	}
	row := it.rows[it.pos]
	it.pos++
	return row, true, nil
}

func loadLexical(ctx context.Context, tx pgx.Tx, recipe lexical.Recipe) (lexical.StatsSummary, error) {
	return loadLexicalRows(ctx, tx, recipe, func() lexicalRowIterator { return &textIterator{tx: tx} })
}

func loadLexicalProjected(ctx context.Context, tx pgx.Tx, recipe lexical.Recipe, rows []chunkText) (lexical.StatsSummary, error) {
	return loadLexicalRows(ctx, tx, recipe, func() lexicalRowIterator { return &projectedRows{rows: rows} })
}

func loadLexicalRows(ctx context.Context, tx pgx.Tx, recipe lexical.Recipe, iterator func() lexicalRowIterator) (lexical.StatsSummary, error) {
	stats, err := lexical.Train(ctx, lexicalRowTexts{rows: iterator()}, recipe)
	if err != nil {
		return lexical.StatsSummary{}, fmt.Errorf("train lexical index: %w", err)
	}
	if len(stats.DF) > 2000000 {
		return lexical.StatsSummary{}, fmt.Errorf("lexical term limit exceeded")
	}
	terms := make([]string, 0, len(stats.DF))
	for term := range stats.DF {
		terms = append(terms, term)
	}
	sort.Strings(terms)
	for start := 0; start < len(terms); start += 2000 {
		batch := &pgx.Batch{}
		end := min(start+2000, len(terms))
		for _, term := range terms[start:end] {
			batch.Queue(`INSERT INTO lexical_df(token,dimension,df) VALUES($1,$2,$3)`, term, lexical.Dimension(term, recipe), stats.DF[term])
		}
		if err = tx.SendBatch(ctx, batch).Close(); err != nil {
			return lexical.StatsSummary{}, fmt.Errorf("insert lexical frequencies: %w", err)
		}
	}
	it := iterator()
	nnz := make([]int, 0, int(stats.N))
	done := false
	for !done {
		batch := &pgx.Batch{}
		for range 2000 {
			row, ok, nextErr := it.NextRow(ctx)
			if nextErr != nil {
				return lexical.StatsSummary{}, nextErr
			}
			if !ok {
				done = true
				break
			}
			v, encodeErr := lexical.Document(row.text, stats, recipe)
			if encodeErr != nil {
				return lexical.StatsSummary{}, fmt.Errorf("encode lexical document: %w", encodeErr)
			}
			batch.Queue(`INSERT INTO chunk(id,document_id,provision_id,ordinal,context_prefix,content,spans,input_sha256,token_count,embedding,sparse) SELECT id,document_id,provision_id,ordinal,context_prefix,content,spans,input_sha256,token_count,embedding,$2::sparsevec FROM build_chunk WHERE id=$1`, row.id, sparseText(v))
			nnz = append(nnz, len(v))
		}
		if batch.Len() > 0 {
			if err = tx.SendBatch(ctx, batch).Close(); err != nil {
				return lexical.StatsSummary{}, fmt.Errorf("write lexical vectors: %w", err)
			}
		}
	}
	return stats.Summary(recipe, nnz), nil
}

//go:build frameworksproof

package proof

import (
	"context"
	"fmt"
	"math"
	"reflect"

	"github.com/jackc/pgx/v5"
)

type corpusVersionRow struct {
	code, version, name, publisher, language, access, licenceKind, licenceURL, released string
	ordinal                                                                             int
	aliases                                                                             []string
	supersedes, amends                                                                  string
}

type corpusControlRow struct {
	code, version, citation, citationNorm, kind, parent, status, title string
	ordinal                                                            int
	supersedes, amends                                                 string
	titleOriginal, body                                                string
	notes, tables                                                      []string
}

type corpusChunkRow struct {
	code, version, citationNorm, content, inputSHA string
	ordinal, tokenCount                            int
	vectorBits                                     []uint32
}

type corpusPostingRow struct {
	code, version, citationNorm, token string
	ordinal, tf                        int
}

func VerifySameGrowthCorpus(ctx context.Context, left, right *pgx.Conn) error {
	leftVersions, err := readCorpusVersions(ctx, left)
	if err != nil {
		return err
	}
	rightVersions, err := readCorpusVersions(ctx, right)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(leftVersions, rightVersions) {
		return fmt.Errorf("corpus versions differ")
	}
	leftControls, err := readCorpusControls(ctx, left)
	if err != nil {
		return err
	}
	rightControls, err := readCorpusControls(ctx, right)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(leftControls, rightControls) {
		return fmt.Errorf("corpus controls differ")
	}
	for _, index := range []string{"public", "body"} {
		leftChunks, chunkErr := readCorpusChunks(ctx, left, index)
		if chunkErr != nil {
			return chunkErr
		}
		rightChunks, chunkErr := readCorpusChunks(ctx, right, index)
		if chunkErr != nil {
			return chunkErr
		}
		if !reflect.DeepEqual(leftChunks, rightChunks) {
			return fmt.Errorf("corpus %s chunks or vectors differ", index)
		}
		leftPostings, postErr := readCorpusPostings(ctx, left, index)
		if postErr != nil {
			return postErr
		}
		rightPostings, postErr := readCorpusPostings(ctx, right, index)
		if postErr != nil {
			return postErr
		}
		if !reflect.DeepEqual(leftPostings, rightPostings) {
			return fmt.Errorf("corpus %s postings differ", index)
		}
	}
	return nil
}

func readCorpusVersions(ctx context.Context, conn *pgx.Conn) ([]corpusVersionRow, error) {
	rows, err := conn.Query(ctx, `SELECT v.framework_code, v.version, f.name, f.publisher, f.aliases, v.language, v.access,
 v.licence_kind, coalesce(v.licence_url,''), v.released::text, v.ordinal,
 coalesce(s.version,''), coalesce(a.version,'')
 FROM framework_version v
 JOIN framework f ON f.code = v.framework_code
 LEFT JOIN framework_version s ON s.id = v.supersedes_id
 LEFT JOIN framework_version a ON a.id = v.amends_id
 ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("query corpus versions: %w", err)
	}
	defer rows.Close()
	var out []corpusVersionRow
	for rows.Next() {
		var r corpusVersionRow
		if err = rows.Scan(&r.code, &r.version, &r.name, &r.publisher, &r.aliases, &r.language, &r.access,
			&r.licenceKind, &r.licenceURL, &r.released, &r.ordinal, &r.supersedes, &r.amends); err != nil {
			return nil, fmt.Errorf("scan corpus version: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func readCorpusControls(ctx context.Context, conn *pgx.Conn) ([]corpusControlRow, error) {
	rows, err := conn.Query(ctx, `SELECT v.framework_code, v.version, c.citation, c.citation_norm, c.kind,
 coalesce(p.citation_norm,''), c.ordinal, c.status, c.title,
 coalesce(s.citation_norm,''), coalesce(a.citation_norm,''),
 coalesce(t.title_original,''), coalesce(t.body,''), coalesce(t.notes, ARRAY[]::text[]), coalesce(t.tables, ARRAY[]::text[])
 FROM control c
 JOIN framework_version v ON v.id = c.version_id
 LEFT JOIN control p ON p.id = c.parent_id
 LEFT JOIN control s ON s.id = c.supersedes_id
 LEFT JOIN control a ON a.id = c.amends_id
 LEFT JOIN control_text t ON t.control_id = c.id
 ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation_norm COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("query corpus controls: %w", err)
	}
	defer rows.Close()
	var out []corpusControlRow
	for rows.Next() {
		var r corpusControlRow
		if err = rows.Scan(&r.code, &r.version, &r.citation, &r.citationNorm, &r.kind,
			&r.parent, &r.ordinal, &r.status, &r.title,
			&r.supersedes, &r.amends,
			&r.titleOriginal, &r.body, &r.notes, &r.tables); err != nil {
			return nil, fmt.Errorf("scan corpus control: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func readCorpusChunks(ctx context.Context, conn *pgx.Conn, index string) ([]corpusChunkRow, error) {
	query := `SELECT v.framework_code, v.version, c.citation_norm, 0, ch.content, ch.input_sha256, ch.token_count, ch.embedding::real[]
 FROM public_chunk ch
 JOIN control c ON c.id = ch.control_id
 JOIN framework_version v ON v.id = ch.version_id
 ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation_norm COLLATE "C"`
	if index == "body" {
		query = `SELECT v.framework_code, v.version, c.citation_norm, ch.ordinal, ch.content, ch.input_sha256, ch.token_count, ch.embedding::real[]
 FROM body_chunk ch
 JOIN control c ON c.id = ch.control_id
 JOIN framework_version v ON v.id = ch.version_id
 ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation_norm COLLATE "C", ch.ordinal`
	}
	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query corpus %s chunks: %w", index, err)
	}
	defer rows.Close()
	var out []corpusChunkRow
	for rows.Next() {
		var r corpusChunkRow
		var rawVec []float32
		if err = rows.Scan(&r.code, &r.version, &r.citationNorm, &r.ordinal, &r.content, &r.inputSHA, &r.tokenCount, &rawVec); err != nil {
			return nil, fmt.Errorf("scan corpus %s chunk: %w", index, err)
		}
		r.vectorBits = make([]uint32, len(rawVec))
		for i, v := range rawVec {
			r.vectorBits[i] = math.Float32bits(v)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func readCorpusPostings(ctx context.Context, conn *pgx.Conn, index string) ([]corpusPostingRow, error) {
	query := `SELECT v.framework_code, v.version, c.citation_norm, 0, p.token, p.tf
 FROM public_posting p
 JOIN public_chunk ch ON ch.id = p.chunk_id
 JOIN control c ON c.id = ch.control_id
 JOIN framework_version v ON v.id = p.version_id
 ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation_norm COLLATE "C", p.token COLLATE "C"`
	if index == "body" {
		query = `SELECT v.framework_code, v.version, c.citation_norm, ch.ordinal, p.token, p.tf
 FROM body_posting p
 JOIN body_chunk ch ON ch.id = p.chunk_id
 JOIN control c ON c.id = ch.control_id
 JOIN framework_version v ON v.id = p.version_id
 ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation_norm COLLATE "C", ch.ordinal, p.token COLLATE "C"`
	}
	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query corpus %s postings: %w", index, err)
	}
	defer rows.Close()
	var out []corpusPostingRow
	for rows.Next() {
		var r corpusPostingRow
		if err = rows.Scan(&r.code, &r.version, &r.citationNorm, &r.ordinal, &r.token, &r.tf); err != nil {
			return nil, fmt.Errorf("scan corpus %s posting: %w", index, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

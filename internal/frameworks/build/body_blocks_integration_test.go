//go:build integration

package build

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type exportedTables map[string][]map[string]json.RawMessage

func exportOf(t *testing.T, conn *pgx.Conn) ([]byte, exportedTables) {
	t.Helper()
	raw, err := OrderedExport(t.Context(), conn)
	require.NoError(t, err)
	var tables exportedTables
	require.NoError(t, json.Unmarshal(raw, &tables))
	return raw, tables
}

func TestDatabase_BodyBlocksFollowTheParseRecipe(t *testing.T) {
	fixture(t)
	ctx := context.Background()
	table := blockTable(textBlocks)
	load := func(rel string, pair recipePair) (*pgx.Conn, databaseInputs) {
		base, _, err := runBlocks(t, rel, table, pair)
		require.NoError(t, err)
		d, err := readTestDatabaseInputs(base, table)
		require.NoError(t, err)
		conn := frameworkDB(t)
		require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
		return conn, d
	}
	two, _ := load("20990101", recipePair{})
	three, inputs := load("20990102", recipePair{4, 8})
	require.NoError(t, schema.CheckSchema(ctx, two, 2))
	require.NoError(t, schema.CheckSchema(ctx, three, 3))

	var arrays, nulls int
	require.NoError(t, three.QueryRow(ctx, `SELECT count(*) FILTER (WHERE jsonb_typeof(t.body_blocks)='array' AND v.framework_code='fw-alpha'),
 count(*) FILTER (WHERE t.body_blocks IS NULL AND v.framework_code='fw-beta') FROM control_text t JOIN control c ON c.id=t.control_id JOIN framework_version v ON v.id=c.version_id`).Scan(&arrays, &nulls))
	require.Positive(t, arrays)
	require.Positive(t, nulls)
	require.Len(t, inputs.controls, arrays+nulls)
	rows, err := three.Query(ctx, `SELECT body,body_blocks::text FROM control_text WHERE body_blocks IS NOT NULL`)
	require.NoError(t, err)
	for rows.Next() {
		var body, blocks string
		require.NoError(t, rows.Scan(&body, &blocks))
		got, decodeErr := parse.DecodeTextBlocks([]byte(blocks), body)
		require.NoError(t, decodeErr)
		require.Equal(t, textBlocks(body), got)
	}
	require.NoError(t, rows.Err())

	_, before := exportOf(t, two)
	raw, after := exportOf(t, three)
	for i, row := range after["control_text"] {
		require.Contains(t, row, "body_blocks")
		require.NotContains(t, before["control_text"][i], "body_blocks")
		delete(row, "body_blocks")
	}
	for name, rows := range before {
		if name != "release" {
			require.Equal(t, rows, after[name], name)
		}
	}
	_, err = three.Exec(ctx, `UPDATE control_text SET body_blocks=jsonb_set(body_blocks,'{0,format}','"literal"') WHERE body_blocks<>'[]'`)
	require.NoError(t, err)
	changed, _ := exportOf(t, three)
	require.NotEqual(t, raw, changed)
}

func TestDatabase_RefusesInvalidBodyBlocksWithoutNamingThem(t *testing.T) {
	fixture(t)
	table := blockTable(textBlocks)
	base, _, err := runBlocks(t, "20990102", table, recipePair{4, 8})
	require.NoError(t, err)
	d, err := readTestDatabaseInputs(base, table)
	require.NoError(t, err)
	d.controls = append([]Control(nil), d.controls...)
	for i := range d.controls {
		if d.controls[i].BodyBlocks != nil {
			d.controls[i].BodyBlocks = []parse.TextBlock{{Format: "text", First: 0, Last: 99}}
		}
	}
	err = loadDatabase(t.Context(), frameworkDB(t), filepath.Clean(base), "20990101", d, fakeEmbedder{})
	require.EqualError(t, err, invalidControlRecord)
}

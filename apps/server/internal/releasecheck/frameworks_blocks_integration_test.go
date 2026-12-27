//go:build integration

package releasecheck

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func useSchemaThreeSteps(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	snapshot, parsed := rowfixture.SchemaThreeSteps(parse.Default())
	_, err := db.Exec(t.Context(), `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2`, snapshot, parsed)
	require.NoError(t, err)
}

func TestCheckFrameworksDatabase_SchemaThreeOutputIsUnchangedByBodyBlocks(t *testing.T) {
	const want = `{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":1,"edge_kinds_present":0}`
	admin, db, name := frameworkSmokeFixtureVersion(t, 3, "ocr")
	check := func() (string, error) {
		client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
		report, err := checkFrameworksDatabase(t.Context(), db, name, client, parse.Default())
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(report)
		require.NoError(t, err)
		return string(raw), nil
	}
	_, err := check()
	require.Error(t, err)
	require.NotContains(t, strings.ToLower(err.Error()), "block")
	useSchemaThreeSteps(t, admin)
	unmarked, err := check()
	require.NoError(t, err)
	require.Equal(t, want, unmarked)
	_, err = admin.Exec(t.Context(), rowfixture.MarkBodies)
	require.NoError(t, err)
	marked, err := check()
	require.NoError(t, err)
	require.Equal(t, want, marked)
}

func TestCheckFrameworksDatabase_RefusesABadBlockListOnAnyRow(t *testing.T) {
	const refused = "frameworks release-check text blocks: Go type serve.failure"
	admin, db, name := frameworkSmokeFixtureVersion(t, 3, "ocr")
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := admin.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	useSchemaThreeSteps(t, admin)
	exec(`INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(2,1,2,'A-2','A-2','control','Invented second title','active')`)
	exec(`INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(2,'Invented',$1,'{}','{}')`, rowfixture.BlockBody)
	check := func() error {
		client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
		_, err := checkFrameworksDatabase(t.Context(), db, name, client, parse.Default())
		return err
	}
	require.NoError(t, check())
	exec(rowfixture.MarkBodies)
	exec(`UPDATE control_text SET body_blocks=$1::text::jsonb WHERE control_id=2`, rowfixture.BlockList)
	require.NoError(t, check())
	for reason, list := range rowfixture.BadBlockLists() {
		t.Run(reason, func(t *testing.T) {
			exec(`UPDATE control_text SET body_blocks=$1::text::jsonb WHERE control_id=2`, list)
			require.EqualError(t, check(), refused)
		})
	}
	exec(`UPDATE control_text SET body_blocks=NULL WHERE control_id=2`)
	require.NoError(t, check())
	exec(`UPDATE control_text SET body_blocks=$1::text::jsonb WHERE control_id=2`, rowfixture.BlockList)
	exec(`UPDATE control_text SET body_blocks='[{"format":"x","first":0,"last":0}]' WHERE control_id=1`)
	require.EqualError(t, check(), refused)
}

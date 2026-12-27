//go:build integration

package releasecheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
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

type countingConn struct {
	net.Conn
	received *atomic.Int64
}

func (c countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.received.Add(int64(n))
	return n, err
}

func countReceived(t *testing.T, db *pgxpool.Pool) (*pgxpool.Pool, *atomic.Int64) {
	t.Helper()
	cfg, received := db.Config(), &atomic.Int64{}
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		return countingConn{conn, received}, err
	}
	counted, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(counted.Close)
	return counted, received
}

func smokeCheck(t *testing.T, db *pgxpool.Pool, name string) error {
	t.Helper()
	client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
	_, err := checkFrameworksDatabase(t.Context(), db, name, client, parse.Default())
	return err
}

func TestCheckFrameworksDatabase_BoundsBlockListsBeforeTheyLeaveTheDatabase(t *testing.T) {
	admin, reader, name := frameworkSmokeFixtureVersion(t, 3, "ocr")
	db, received := countReceived(t, reader)
	useSchemaThreeSteps(t, admin)
	const lines = 16384
	_, err := admin.Exec(t.Context(), `UPDATE control_text SET body=rtrim(repeat(E'a\n',$1),E'\n'),
 body_blocks=(SELECT jsonb_agg(jsonb_build_object('format','literal','first',i,'last',i) ORDER BY i) FROM generate_series(0,$1-1) i)`, lines)
	require.NoError(t, err)
	require.NoError(t, smokeCheck(t, db, name))
	_, err = admin.Exec(t.Context(), `UPDATE control_text SET body='a',body_blocks=jsonb_build_array(repeat('a',8*1024*1024))`)
	require.NoError(t, err)
	received.Store(0)
	require.EqualError(t, smokeCheck(t, db, name), "frameworks release-check text blocks: Go type serve.failure")
	require.Less(t, received.Load(), int64(1<<20))
}

func TestCheckFrameworksDatabase_RefusesControlsWithoutReadableText(t *testing.T) {
	const refused = "frameworks release-check text blocks: Go type serve.failure"
	for _, version := range []int{2, 3} {
		admin, db, name := frameworkSmokeFixtureVersion(t, version, "ocr")
		if version == 3 {
			useSchemaThreeSteps(t, admin)
		}
		exec := func(sql string) {
			t.Helper()
			_, err := admin.Exec(t.Context(), sql)
			require.NoError(t, err)
		}
		exec(`INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(2,1,2,'A-2','A-2','control','Invented second title','active')`)
		require.EqualError(t, smokeCheck(t, db, name), refused, "schema %d without the row", version)
		exec(`INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(2,'','','{}','{}');
 ALTER TABLE control_text ALTER title_original DROP NOT NULL,ALTER body DROP NOT NULL,ALTER notes DROP NOT NULL,ALTER tables DROP NOT NULL`)
		require.NoError(t, smokeCheck(t, db, name))
		for change, restore := range map[string]string{
			`title_original=NULL`:             `title_original=''`,
			`body=NULL`:                       `body=''`,
			`notes=NULL`:                      `notes='{}'`,
			`tables=NULL`:                     `tables='{}'`,
			`notes=ARRAY['Invented',NULL]`:    `notes='{}'`,
			`tables=ARRAY[NULL,'Invented']`:   `tables='{}'`,
			`notes='{{Invented},{Invented}}'`: `notes='{}'`,
		} {
			t.Run(fmt.Sprintf("schema %d/%s", version, change), func(t *testing.T) {
				exec(`UPDATE control_text SET ` + change + ` WHERE control_id=2`)
				err := smokeCheck(t, db, name)
				require.Error(t, err)
				require.Contains(t, err.Error(), "frameworks release-check text blocks: ")
				exec(`UPDATE control_text SET ` + restore + ` WHERE control_id=2`)
				require.NoError(t, smokeCheck(t, db, name))
			})
		}
	}
}

func useBenchmarkEdition(t *testing.T, admin *pgxpool.Pool) {
	t.Helper()
	const id = "cisbenchgcpfoundation-v5-0-1-pdf"
	entry, ok := parse.Default().Requirements(id)
	require.True(t, ok)
	_, parsed := rowfixture.SchemaThreeSteps(parse.Default())
	pages := steprecipe.BindingFor(id, entry).Map()
	pages["ocr_pages"] = false
	parsed.Parameters["parsers"] = append([]any{pages}, parsed.Parameters["parsers"].([]any)...)
	parsed.Parameters["pdf_runtime_sha256"] = strings.Repeat("a", 64)
	_, err := admin.Exec(t.Context(), `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(2,$1,'Invented Benchmark','Invented','{}')`, entry.EditionCode)
	require.NoError(t, err)
	_, err = admin.Exec(t.Context(), `ALTER TABLE framework_version DISABLE TRIGGER USER`)
	require.NoError(t, err)
	_, err = admin.Exec(t.Context(), `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(2,$1,$2,'en','licensed','invented','2099-01-01',1)`, entry.EditionCode, entry.EditionVersion) //nolint:misspell // Database column name.
	require.NoError(t, err)
	_, err = admin.Exec(t.Context(), `ALTER TABLE framework_version ENABLE TRIGGER USER`)
	require.NoError(t, err)
	_, err = admin.Exec(t.Context(), `UPDATE release SET parse_recipe=$1,framework_count=2,version_count=2,control_count=3`, parsed)
	require.NoError(t, err)
	_, err = admin.Exec(t.Context(), `INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES
 (2,2,1,'1','1','section','Invented section','active'),(3,2,2,'2','2','section','Invented empty section','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables,body_blocks) VALUES
 (2,'Invented','Invented body','{}','{}','[{"format":"text","first":0,"last":0}]'),(3,'Invented','','{}','{}','[]')`)
	require.NoError(t, err)
}

func TestCheckFrameworksDatabase_RequiresAListForEveryBenchmarkControl(t *testing.T) {
	admin, db, name := frameworkSmokeFixtureVersion(t, 3, "ocr")
	useSchemaThreeSteps(t, admin)
	useBenchmarkEdition(t, admin)
	require.NoError(t, smokeCheck(t, db, name))
	for _, control := range []int{2, 3} {
		_, err := admin.Exec(t.Context(), `UPDATE control_text SET body_blocks=NULL WHERE control_id=$1`, control)
		require.NoError(t, err)
		require.EqualError(t, smokeCheck(t, db, name), "frameworks release-check text blocks: Go type serve.failure", "control %d", control)
		_, err = admin.Exec(t.Context(), `UPDATE control_text SET body_blocks=CASE WHEN body='' THEN '[]' ELSE '[{"format":"text","first":0,"last":0}]'::jsonb END WHERE control_id=$1`, control)
		require.NoError(t, err)
		require.NoError(t, smokeCheck(t, db, name))
	}
}

func TestCheckFrameworksDatabase_BoundsTheTextBeforeItLeavesTheDatabase(t *testing.T) {
	const most = `UPDATE control_text SET title_original=repeat('é',100000),body=repeat('a',600000),
 notes=ARRAY[repeat('é',300000),'',repeat('b',299999)],tables=ARRAY[repeat('c',300000),'c'] WHERE control_id=2`
	for _, version := range []int{2, 3} {
		t.Run(fmt.Sprintf("schema %d", version), func(t *testing.T) {
			admin, reader, name := frameworkSmokeFixtureVersion(t, version, "ocr")
			db, received := countReceived(t, reader)
			if version == 3 {
				useSchemaThreeSteps(t, admin)
			}
			exec := func(sql string) {
				t.Helper()
				_, err := admin.Exec(t.Context(), sql)
				require.NoError(t, err)
			}
			exec(`INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(2,1,2,'A-2','A-2','control','Invented second title','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(2,'','','{}','{}')`)
			exec(most)
			if version == 3 {
				exec(`UPDATE control_text SET body_blocks='[{"format":"text","first":0,"last":0}]' WHERE control_id=2`)
			}
			require.NoError(t, smokeCheck(t, db, name))
			for _, change := range []string{
				`title_original=title_original||'a'`, `body=body||'a'`, `notes=notes||'a'::text`, `tables=tables||'a'::text`,
				`title_original='',body='a',tables='{}',notes=array_fill(''::text,ARRAY[2000001])`,
			} {
				exec(`UPDATE control_text SET ` + change + ` WHERE control_id=2`)
				received.Store(0)
				require.EqualError(t, smokeCheck(t, db, name), "frameworks release-check text blocks: Go type serve.failure", change)
				require.Less(t, received.Load(), int64(1<<18), change)
				exec(most)
			}
		})
	}
}

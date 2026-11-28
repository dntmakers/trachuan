//go:build integration

package build

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawreview"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestLawReview_RestoredRelease(t *testing.T) {
	admin, cfg, name := offlineFixture(t)
	ctx := context.Background()
	cfg.PgRestore = os.Getenv("CORPUS_PG_RESTORE")
	if cfg.PgRestore == "" {
		cfg.PgRestore = "pg_restore"
	}
	require.NoError(t, writeMarker(ctx, admin, name, "owned"))
	owns := func(raw string) bool { return raw == "owned" }
	path := filepath.Join(t.TempDir(), "law.dump")
	require.NoError(t, WithDatabase(ctx, cfg, name, "owned", owns, func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `CREATE TABLE release(singleton boolean, country text, rel text, schema_version integer, source_manifest_hash text, build_input_hash text, build_recipe_hash text, dense_recipe jsonb, chunk_recipe jsonb, lexical_recipe jsonb, retrieval_recipe jsonb);
INSERT INTO release VALUES(true,'vn','20990101',9,'source','input','recipe','{"dense":1}','{"chunk":2}','{"lexical":3}','{"retrieval":4}');
CREATE TABLE document(id bigint CHECK (id > 0), key text, number_norm text, text_source text, text_complete boolean, status_class text, status_basis text, is_current boolean, validity_conflict boolean, eff_from date, eff_to date);
INSERT INTO document VALUES(1,'vn:vbpl:1','1','source_tree',true,'in_force','source_status',true,false,NULL,NULL);
CREATE TABLE coverage_gap(stage text, kind text, item_key text);
CREATE TABLE provision(id bigint,parent_id bigint,kind text,label text,heading text,ordinal integer,preorder integer,text text,anchor text,node_id text,locator text,document_id bigint);
INSERT INTO provision VALUES(1,NULL,'dieu','','',1,1,'A reviewed duty.','dieu-5','a',NULL,1);
INSERT INTO document SELECT i,'vn:vbpl:'||i,'1','source_tree',i<>3,'in_force','source_status',true,false,NULL,NULL FROM generate_series(2,7) i;
INSERT INTO coverage_gap VALUES('build','baseline_served','vn:vbpl:2');
INSERT INTO provision VALUES
(20,NULL,'dieu','','',1,1,'A reviewed duty.','dieu-5','a',NULL,2),
(30,NULL,'dieu','','',1,1,'A reviewed duty.','dieu-5','a',NULL,3),
(40,NULL,'dieu','','',1,1,'A reviewed duty.','dieu-5','a',NULL,4),
(41,NULL,'dieu','','',2,2,'Another duty.','dieu-5~2','b',NULL,4),
(50,NULL,'dieu','','Changed',1,1,'Clause two duty.','dieu-5','a',NULL,5),
(51,50,'khoan','','',1,2,'Clause two duty.','dieu-5/khoan-2','b',NULL,5),
(52,NULL,'dieu','','',2,3,'Another duty.','dieu-5~2','c',NULL,5),
(60,NULL,'dieu','','Heading',1,1,'Introduction. Clause two duty.','dieu-5','a',NULL,6),
(61,60,'khoan','','',1,2,'Clause two duty.','dieu-5/khoan-2','b',NULL,6),
(70,NULL,'dieu','','',1,1,'Repeated duty. Repeated duty.','dieu-5','a',NULL,7),
(71,70,'khoan','','',1,2,'Repeated duty.','dieu-5/khoan-1','b',NULL,7);`)
		if err != nil {
			return err
		}
		return DumpDatabase(ctx, cfg, name, path)
	}))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	digest := sha256.Sum256(data)
	templateConfig, err := pgx.ParseConfig(cfg.BuilderURL)
	require.NoError(t, err)
	templateConfig.Database = cfg.Template
	template, err := pgx.ConnectConfig(ctx, templateConfig)
	require.NoError(t, err)
	versions := map[string]string{}
	rows, err := template.Query(ctx, `SELECT extname,extversion FROM pg_extension WHERE extname IN ('vector','ltree')`)
	require.NoError(t, err)
	for rows.Next() {
		var extension, version string
		require.NoError(t, rows.Scan(&extension, &version))
		versions[extension] = version
	}
	require.NoError(t, rows.Err())
	rows.Close()
	require.NoError(t, template.Close(ctx))
	r := lawreview.Release{Country: "vn", Rel: "20990101", ManifestSHA256: fmt.Sprintf("%064d", 0), DumpPath: path, DumpSHA256: fmt.Sprintf("%x", digest), DumpSize: int64(len(data)), Extensions: versions, SchemaVersion: 9, DumpObject: "vn/20990101/corpus.dump"}
	r.Recipes = lawreview.Recipes{Dense: []byte(`{"dense":1}`), Chunk: []byte(`{"chunk":2}`), Lexical: []byte(`{"lexical":3}`), Retrieval: []byte(`{"retrieval":4}`)}
	link := knowledge.ControlLawLink{ID: "law-one", TargetKey: "vn:vbpl:1", TargetAnchor: "dieu-5", Quote: "A reviewed duty.", Contract: 1, TargetOwnSHA256: knowledge.Hash("A reviewed duty."), TargetDepends: knowledge.ProvisionDepends{NumberNorm: "1", TextSource: "source_tree", TextSHA256: knowledge.Hash("A reviewed duty."), HeadingSHA256: knowledge.Hash("")}}
	var before int
	require.NoError(t, admin.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE left(datname,10)='lawreview_'`).Scan(&before))
	realRestore, err := exec.LookPath(cfg.PgRestore)
	require.NoError(t, err)
	marker := filepath.Join(t.TempDir(), "restore-called")
	wrapper := filepath.Join(t.TempDir(), "pg_restore")
	require.NoError(t, os.WriteFile(wrapper, []byte(fmt.Sprintf("#!/bin/sh\nprintf x >> %q\nexec %q \"$@\"\n", marker, realRestore)), 0700))
	restore := lawreview.Config{BuilderURL: cfg.BuilderURL, BuilderRole: templateConfig.User, Template: cfg.Template, PgRestore: wrapper}
	wrongRole := restore
	wrongRole.BuilderRole = "invented_other_builder"
	_, err = lawreview.Freeze(ctx, r, nil, wrongRole)
	require.ErrorContains(t, err, "builder role")
	require.NoFileExists(t, marker)
	var afterRole int
	require.NoError(t, admin.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE left(datname,10)='lawreview_'`).Scan(&afterRole))
	require.Equal(t, before, afterRole)
	_, err = admin.Exec(ctx, `ALTER ROLE `+pgx.Identifier{templateConfig.User}.Sanitize()+` NOCREATEDB`)
	require.NoError(t, err)
	_, roleErr := lawreview.Freeze(ctx, r, nil, restore)
	_, resetErr := admin.Exec(ctx, `ALTER ROLE `+pgx.Identifier{templateConfig.User}.Sanitize()+` CREATEDB`)
	require.NoError(t, resetErr)
	require.ErrorContains(t, roleErr, "builder role")
	require.NoFileExists(t, marker)
	require.NoError(t, admin.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE left(datname,10)='lawreview_'`).Scan(&afterRole))
	require.Equal(t, before, afterRole)
	links := []knowledge.ControlLawLink{link}
	for i := 2; i <= 7; i++ {
		entry := link
		entry.ID = fmt.Sprintf("law-%d", i)
		entry.TargetKey = fmt.Sprintf("vn:vbpl:%d", i)
		if i == 5 {
			entry.TargetAnchor = "dieu-5/khoan-2"
		}
		links = append(links, entry)
	}
	clause := links[5]
	clause.ID, clause.TargetAnchor = "law-clause", "dieu-5/khoan-2"
	links = append(links, clause)
	docs, err := lawreview.Freeze(ctx, r, links, restore)
	require.NoError(t, err)
	require.Equal(t, lawreview.Projection{Text: "A reviewed duty."}, docs[link.TargetKey].Projections[link.TargetAnchor])
	outcomes, err := lawreview.Check([]knowledge.ControlLawLink{link}, docs)
	require.NoError(t, err)
	require.Equal(t, knowledge.OutcomeApplied, outcomes[0].Outcome)
	for _, tc := range []struct {
		index  int
		reason string
	}{{1, "2"}, {2, "2"}, {3, "3"}, {4, "3"}, {6, "3"}} {
		result, checkErr := lawreview.Evaluate(links[tc.index], docs[links[tc.index].TargetKey])
		require.NoError(t, checkErr)
		require.Equal(t, tc.reason, result.Reason)
	}
	article := links[5]
	article.Quote = "Clause two duty."
	article.TargetDepends.TextSHA256 = knowledge.Hash("Introduction. Clause two duty.")
	article.TargetDepends.HeadingSHA256 = knowledge.Hash("Heading")
	article.TargetOwnSHA256 = knowledge.Hash("Introduction.")
	_, err = lawreview.Evaluate(article, docs[article.TargetKey])
	require.ErrorContains(t, err, "quote is not in target own text")
	article.TargetAnchor = "dieu-5/khoan-2"
	article.TargetDepends.HeadingSHA256 = knowledge.Hash("")
	article.TargetDepends.TextSHA256 = knowledge.Hash("Clause two duty.")
	article.TargetDepends.Ancestors = []knowledge.Ancestor{{Anchor: "dieu-5", HeadingSHA256: knowledge.Hash("Heading")}}
	article.TargetOwnSHA256 = knowledge.Hash("Clause two duty.")
	result, err := lawreview.Evaluate(article, docs[article.TargetKey])
	require.NoError(t, err)
	require.Equal(t, knowledge.OutcomeApplied, result.Outcome)
	article.TargetDepends.Ancestors[0].HeadingSHA256 = knowledge.Hash("Earlier")
	result, err = lawreview.Evaluate(article, docs[article.TargetKey])
	require.NoError(t, err)
	require.Equal(t, "4", result.Reason)
	require.NoError(t, os.Remove(marker))
	originalVersion := r.Extensions["vector"]
	r.Extensions["vector"] = "0.0-invented"
	_, err = lawreview.Freeze(ctx, r, []knowledge.ControlLawLink{link}, restore)
	require.ErrorContains(t, err, "extension")
	require.NoFileExists(t, marker)
	r.Extensions["vector"] = originalVersion
	mutateTemplate := func(sql string) {
		conn, connectErr := pgx.ConnectConfig(ctx, templateConfig)
		require.NoError(t, connectErr)
		_, execErr := conn.Exec(ctx, sql)
		require.NoError(t, execErr)
		require.NoError(t, conn.Close(ctx))
	}
	for _, tc := range []struct{ add, remove string }{
		{"CREATE TABLE stray(value integer)", "DROP TABLE stray"},
		{"CREATE FUNCTION stray() RETURNS integer LANGUAGE sql AS 'SELECT 1'", "DROP FUNCTION stray()"},
		{"CREATE EXTENSION pg_trgm", "DROP EXTENSION pg_trgm"},
		{"CREATE COLLATION stray (provider = libc, locale = 'C')", "DROP COLLATION stray"},
		{"ALTER DEFAULT PRIVILEGES GRANT SELECT ON TABLES TO PUBLIC", "ALTER DEFAULT PRIVILEGES REVOKE SELECT ON TABLES FROM PUBLIC"},
	} {
		mutateTemplate(tc.add)
		_, err = lawreview.Freeze(ctx, r, []knowledge.ControlLawLink{link}, restore)
		require.ErrorContains(t, err, "template")
		require.NoFileExists(t, marker)
		mutateTemplate(tc.remove)
	}
	adminTemplateConfig := admin.Config().Copy()
	adminTemplateConfig.Database = cfg.Template
	adminTemplate, err := pgx.ConnectConfig(ctx, adminTemplateConfig)
	require.NoError(t, err)
	_, err = adminTemplate.Exec(ctx, `CREATE FOREIGN DATA WRAPPER stray_fdw; CREATE SERVER stray_server FOREIGN DATA WRAPPER stray_fdw; CREATE USER MAPPING FOR PUBLIC SERVER stray_server`)
	require.NoError(t, err)
	require.NoError(t, adminTemplate.Close(ctx))
	_, err = lawreview.Freeze(ctx, r, []knowledge.ControlLawLink{link}, restore)
	require.ErrorContains(t, err, "template")
	require.NoFileExists(t, marker)
	adminTemplate, err = pgx.ConnectConfig(ctx, adminTemplateConfig)
	require.NoError(t, err)
	_, err = adminTemplate.Exec(ctx, `DROP USER MAPPING FOR PUBLIC SERVER stray_server; DROP SERVER stray_server; DROP FOREIGN DATA WRAPPER stray_fdw`)
	require.NoError(t, err)
	require.NoError(t, adminTemplate.Close(ctx))
	for _, name := range []string{"dense", "chunk", "lexical", "retrieval"} {
		wrong := r
		switch name {
		case "dense":
			wrong.Recipes.Dense = []byte(`{"different":1}`)
		case "chunk":
			wrong.Recipes.Chunk = []byte(`{"different":1}`)
		case "lexical":
			wrong.Recipes.Lexical = []byte(`{"different":1}`)
		case "retrieval":
			wrong.Recipes.Retrieval = []byte(`{"different":1}`)
		}
		_, mismatchErr := lawreview.Freeze(ctx, wrong, []knowledge.ControlLawLink{link}, restore)
		require.ErrorContains(t, mismatchErr, "identity mismatch")
	}
	for _, tc := range []struct{ name, add, remove, expected string }{
		{"row-security", "ALTER TABLE public.document ENABLE ROW LEVEL SECURITY", "ALTER TABLE public.document DISABLE ROW LEVEL SECURITY", "filter law dump"},
		{"view", "CREATE VIEW public.stray AS SELECT 1 AS value", "DROP VIEW public.stray", "filter law dump"},
		{"schema", "CREATE SCHEMA stray", "DROP SCHEMA stray", "restored catalog"},
		{"function", "CREATE FUNCTION public.stray() RETURNS integer LANGUAGE sql AS 'SELECT 1'", "DROP FUNCTION public.stray()", "filter law dump"},
		{"trigger", "CREATE FUNCTION public.stray() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'; CREATE TRIGGER stray BEFORE INSERT ON public.document FOR EACH ROW EXECUTE FUNCTION public.stray()", "DROP TRIGGER stray ON public.document; DROP FUNCTION public.stray()", "filter law dump"},
		{"type", "CREATE TYPE public.stray AS ENUM ('a')", "DROP TYPE public.stray", "filter law dump"},
	} {
		t.Run("dump-"+tc.name, func(t *testing.T) {
			sourceConfig := templateConfig.Copy()
			sourceConfig.Database = name
			source, sourceErr := pgx.ConnectConfig(ctx, sourceConfig)
			require.NoError(t, sourceErr)
			defer func() { require.NoError(t, source.Close(ctx)) }()
			_, sourceErr = source.Exec(ctx, tc.add)
			require.NoError(t, sourceErr)
			defer func() { _, cleanupErr := source.Exec(ctx, tc.remove); require.NoError(t, cleanupErr) }()
			extraDump := filepath.Join(t.TempDir(), "law.dump")
			require.NoError(t, DumpDatabase(ctx, cfg, name, extraDump))
			bytes, readErr := os.ReadFile(extraDump)
			require.NoError(t, readErr)
			sum := sha256.Sum256(bytes)
			extra := r
			extra.DumpPath, extra.DumpSHA256, extra.DumpSize = extraDump, fmt.Sprintf("%x", sum), int64(len(bytes))
			_, checkErr := lawreview.Freeze(ctx, extra, []knowledge.ControlLawLink{link}, restore)
			require.ErrorContains(t, checkErr, tc.expected)
		})
	}
	r.Rel = "20990102"
	failed, err := lawreview.Freeze(ctx, r, []knowledge.ControlLawLink{link}, restore)
	require.ErrorContains(t, err, "identity mismatch")
	require.Nil(t, failed)
	var after int
	require.NoError(t, admin.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE left(datname,10)='lawreview_'`).Scan(&after))
	require.Equal(t, before, after)
	var exists bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.True(t, exists)
}

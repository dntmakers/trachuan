//go:build integration

package lawinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

type syntheticFixture struct {
	admin      *pgx.Conn
	builder    testpg.Builder
	rel        string
	dumpPath   string
	dumpBytes  []byte
	dumpSHA    string
	extensions map[string]string
	recipes    lawreview.Recipes
	pgRestore  string
}

func buildSyntheticLawDump(t *testing.T) syntheticFixture {
	t.Helper()
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	admin, _, err := testpg.OpenAdministrator(ctx)
	if err != nil {
		t.Fatalf("open administrator: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })

	rel := testpg.Release(t)
	dbURL := testpg.NewDatabase(t, "vector", "ltree")
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect synthetic law db: %v", err)
	}
	if err = corpusdb.Apply(ctx, conn, 1024); err != nil {
		_ = conn.Close(ctx)
		t.Fatalf("apply schema 9: %v", err)
	}

	dense := `{"version":1,"query_hash":"` + strings.Repeat("a", 64) + `"}`
	chunk := `{"version":1}`
	lexical := `{"version":1}`
	retrieval := `{"version":1}`
	fetchSHA := strings.Repeat("b", 64)

	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{
			`INSERT INTO release (singleton,country,rel,schema_version,taxonomy_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,lexical_stats,source_manifest_hash,build_input_hash,build_recipe_hash,evaluation_summary,built_at)
VALUES (true,'vn',$1,9,'',$2::jsonb,$3::jsonb,$4::jsonb,$5::jsonb,'{}'::jsonb,$6,$6,$6,'{"status":"not_run","release_eligible":false}'::jsonb,now())`,
			[]any{rel, dense, chunk, lexical, retrieval, fetchSHA},
		},
		{
			`INSERT INTO document (id,country,key,number,number_norm,title,doc_type,issuer,class,source,eff_from,raw_issue_date,raw_eff_from,raw_eff_to,status_code,status_name,status_class,status_basis,validity_conflict,is_current,is_consolidated,text_source,text_complete,content_state,fetch_sha256)
VALUES
(1,'vn','vn:vbpl:1','01/2099','01/2099','Synthetic Plain','luat','Quoc hoi','primary','vbpl','2099-01-01','','','','1','Con hieu luc','in_force','source_status',false,true,false,'source_tree',true,'indexed',$1),
(2,'vn','vn:vbpl:2','02/2099','02/2099','Synthetic Ambiguous','luat','Quoc hoi','primary','vbpl',NULL,'','','','1','Con hieu luc','in_force','source_status',false,true,false,'source_tree',true,'indexed',$1),
(3,'vn','vn:vbpl:3','03/2099','03/2099','Synthetic Parent Child','luat','Quoc hoi','primary','vbpl',NULL,'','','','1','Con hieu luc','in_force','source_status',false,true,false,'source_tree',true,'indexed',$1),
(4,'vn','vn:vbpl:4','04/2099','04/2099','Synthetic Ambiguous Own','luat','Quoc hoi','primary','vbpl',NULL,'','','','1','Con hieu luc','in_force','source_status',false,true,false,'source_tree',true,'indexed',$1),
(5,'vn','vn:vbpl:5','05/2099','05/2099','Synthetic Baseline','luat','Quoc hoi','primary','vbpl',NULL,'','','','1','Con hieu luc','in_force','source_status',false,true,false,'source_tree',false,'indexed',$1),
(6,'vn','vn:vbpl:6','06/2099','06/2099','Synthetic Incomplete','luat','Quoc hoi','primary','vbpl',NULL,'','','','1','Con hieu luc','in_force','source_status',false,true,false,'source_tree',false,'indexed',$1)`,
			[]any{fetchSHA},
		},
		{
			`INSERT INTO coverage_gap (id,kind,document_id,document_key,stage,item_key,detail,message,note)
VALUES (1,'baseline_served',5,'vn:vbpl:5','build','vn:vbpl:5','1','baseline served','')`,
			nil,
		},
		{
			`INSERT INTO provision (id,document_id,parent_id,node_id,kind,label,heading,ordinal,preorder,path,text,anchor,locator)
VALUES
(10,1,NULL,'n10','chuong','Chương I','Quy định chung',1,1,'n1','Chương I','chuong-1',NULL),
(11,1,10,'n11','dieu','Điều 5','Phạm vi',1,2,'n1.n2','A plain reviewed duty.','dieu-5',NULL),

(20,2,NULL,'n20','dieu','Điều 5','First',1,1,'n1','First article text.','dieu-5',NULL),
(21,2,20,'n21','khoan','Khoản 2','',1,2,'n1.n2','Clause under ambiguous parent.','dieu-5/khoan-2',NULL),
(22,2,NULL,'n22','dieu','Điều 5','Duplicate',2,3,'n3','Second duplicate article.','dieu-5~2',NULL),

(30,3,NULL,'n30','dieu','Điều 6','Parent Heading',1,1,'n1','Parent lead. Child exclusive duty.','dieu-6',NULL),
(31,3,30,'n31','khoan','Khoản 1','',1,2,'n1.n2','Child exclusive duty.','dieu-6/khoan-1',NULL),

(40,4,NULL,'n40','dieu','Điều 7','',1,1,'n1','Repeated duty. Repeated duty.','dieu-7',NULL),
(41,4,40,'n41','khoan','Khoản 1','',1,2,'n1.n2','Repeated duty.','dieu-7/khoan-1',NULL),

(60,6,NULL,'n60','dieu','Điều 1','Incomplete Heading',1,1,'n1','Standalone incomplete document text.','dieu-1',NULL)`,
			nil,
		},
	} {
		if _, err = conn.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			_ = conn.Close(ctx)
			t.Fatalf("seed synthetic law db: %v", err)
		}
	}

	extensions := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT extname,extversion FROM pg_extension WHERE extname IN ('vector','ltree')`)
	if err != nil {
		_ = conn.Close(ctx)
		t.Fatalf("query extensions: %v", err)
	}
	for rows.Next() {
		var name, version string
		if err = rows.Scan(&name, &version); err != nil {
			rows.Close()
			_ = conn.Close(ctx)
			t.Fatal(err)
		}
		extensions[name] = version
	}
	rows.Close()
	if err = conn.Close(ctx); err != nil {
		t.Fatal(err)
	}

	pgDump := os.Getenv("CORPUS_PG_DUMP")
	if pgDump == "" {
		pgDump = "pg_dump"
	}
	pgRestore := os.Getenv("CORPUS_PG_RESTORE")
	if pgRestore == "" {
		pgRestore = "pg_restore"
	}
	dumpDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dumpPath := filepath.Join(dumpDir, "corpus.dump")
	cmd := exec.CommandContext(ctx, pgDump, "--format=custom", "--no-comments", "--file", dumpPath, dbURL)
	if out, dumpErr := cmd.CombinedOutput(); dumpErr != nil {
		t.Fatalf("pg_dump: %v: %s", dumpErr, out)
	}
	dumpBytes, err := os.ReadFile(dumpPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(dumpBytes)
	return syntheticFixture{
		admin:      admin,
		builder:    builder,
		rel:        rel,
		dumpPath:   dumpPath,
		dumpBytes:  dumpBytes,
		dumpSHA:    hex.EncodeToString(sum[:]),
		extensions: extensions,
		recipes: lawreview.Recipes{
			Dense:     []byte(dense),
			Chunk:     []byte(chunk),
			Lexical:   []byte(lexical),
			Retrieval: []byte(retrieval),
		},
		pgRestore: pgRestore,
	}
}

func (f syntheticFixture) prepareForRel(t *testing.T, schemaVersion int, rel string) ([]byte, []byte, *os.File, verifierFunc, string) {
	t.Helper()
	var denseObj, chunkObj, lexicalObj, retrievalObj map[string]any
	for _, pair := range []struct {
		raw []byte
		dst *map[string]any
	}{
		{f.recipes.Dense, &denseObj},
		{f.recipes.Chunk, &chunkObj},
		{f.recipes.Lexical, &lexicalObj},
		{f.recipes.Retrieval, &retrievalObj},
	} {
		dec := json.NewDecoder(bytes.NewReader(pair.raw))
		dec.UseNumber()
		if err := dec.Decode(pair.dst); err != nil {
			t.Fatal(err)
		}
	}
	m := releaseverify.Manifest{
		"country":        "vn",
		"rel":            rel,
		"sequence":       json.Number("3"),
		"schema_version": json.Number(fmt.Sprintf("%d", schemaVersion)),
		"dump": map[string]any{
			"object": "vn/" + rel + "/corpus.dump",
			"sha256": f.dumpSHA,
			"size":   json.Number(fmt.Sprintf("%d", len(f.dumpBytes))),
		},
		"extensions": map[string]any{
			"vector": f.extensions["vector"],
			"ltree":  f.extensions["ltree"],
		},
		"recipes": map[string]any{
			"dense":     denseObj,
			"chunk":     chunkObj,
			"lexical":   lexicalObj,
			"retrieval": retrievalObj,
		},
	}
	mBytes, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	mSum := sha256.Sum256(mBytes)
	mSHA := hex.EncodeToString(mSum[:])
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	dumpPath := filepath.Join(t.TempDir(), "corpus.dump")
	if err = os.WriteFile(dumpPath, f.dumpBytes, 0600); err != nil {
		t.Fatal(err)
	}
	dumpFile, err := os.Open(dumpPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dumpFile.Close() })
	return mBytes, bundle, dumpFile, stubVerifier(m, "vn", rel, mBytes, bundle, mSHA), dumpPath
}

func (f syntheticFixture) verified(t *testing.T) (*Verified, string) {
	t.Helper()
	mBytes, bundle, dumpFile, verify, dumpPath := f.prepareForRel(t, 9, f.rel)
	v, err := verifyOpened(context.Background(), "vn", f.rel, mBytes, bundle, dumpFile, verify)
	if err != nil {
		t.Fatalf("verifyOpened: %v", err)
	}
	t.Cleanup(func() { _ = v.Close() })
	return v, dumpPath
}

func assertNoLeakedScratchDatabases(t *testing.T, admin *pgx.Conn, role, template string, recordedNames []string) {
	t.Helper()
	ctx := context.Background()
	for _, name := range recordedNames {
		var exists bool
		if err := admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Fatalf("scratch database %s was not dropped", name)
		}
	}
	rows, err := admin.Query(ctx, `SELECT d.datname FROM pg_catalog.pg_database d JOIN pg_catalog.pg_roles r ON r.oid=d.datdba WHERE r.rolname=$1 AND d.datname<>$2`, role, template)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var leaked []string
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		leaked = append(leaked, name)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(leaked) != 0 {
		t.Fatalf("builder role %s leaked databases: %v", role, leaked)
	}
}

func readLines(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func TestRestore_ProjectionAndGuards(t *testing.T) {
	ctx := context.Background()
	f := buildSyntheticLawDump(t)

	realRestore, err := exec.LookPath(f.pgRestore)
	if err != nil {
		t.Fatalf("look up pg_restore: %v", err)
	}
	tempDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logDir := t.TempDir()
	dbLog := filepath.Join(logDir, "dbnames")
	argLog := filepath.Join(logDir, "args")
	wrapper := filepath.Join(logDir, "pg_restore")
	script := fmt.Sprintf(`#!/bin/sh
prev=""
for a in "$@"; do
  if [ "$prev" = "--dbname" ]; then
    printf '%%s\n' "$a" >> %q
  fi
  prev="$a"
done
printf '%%s\n' "$prev" >> %q
exec %q "$@"
`, dbLog, argLog, realRestore)
	if err = os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := RestoreConfig{
		BuilderURL:  f.builder.URL,
		BuilderRole: f.builder.Role,
		Template:    f.builder.Template,
		PgRestore:   wrapper,
		TempDir:     tempDir,
	}

	t.Run("schema-8-refused-at-verify-before-db", func(t *testing.T) {
		mBytes, bundle, dumpFile, verify, _ := f.prepareForRel(t, 8, f.rel)
		v8, verifyErr := verifyOpened(ctx, "vn", f.rel, mBytes, bundle, dumpFile, verify)
		if verifyErr == nil || v8 != nil {
			t.Fatalf("accepted schema 8: v=%v err=%v", v8, verifyErr)
		}
		if len(readLines(argLog)) != 0 {
			t.Fatal("pg_restore was invoked for schema 8")
		}
		assertNoLeakedScratchDatabases(t, f.admin, f.builder.Role, f.builder.Template, nil)
	})

	t.Run("empty-targets-skips-restore", func(t *testing.T) {
		v9, _ := f.verified(t)
		res, restoreErr := Restore(ctx, v9, nil, RestoreConfig{})
		if restoreErr != nil {
			t.Fatalf("Restore(empty targets): %v", restoreErr)
		}
		if res.Release != v9.Release() || len(res.Projection.Targets) != 0 || res.Projection.Version != ProjectionVersion {
			t.Fatalf("unexpected empty restore result: %+v", res)
		}
		if len(readLines(argLog)) != 0 {
			t.Fatal("pg_restore was invoked for empty targets")
		}
	})

	t.Run("role-mismatch-refused-before-db-creation", func(t *testing.T) {
		v9, _ := f.verified(t)
		wrongRole := cfg
		wrongRole.BuilderRole = "invented_wrong_role"
		if _, restoreErr := Restore(ctx, v9, []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, wrongRole); restoreErr == nil {
			t.Fatal("accepted mismatched builder role")
		}
		if len(readLines(argLog)) != 0 {
			t.Fatal("pg_restore was invoked on role mismatch")
		}
		assertNoLeakedScratchDatabases(t, f.admin, f.builder.Role, f.builder.Template, nil)
	})

	t.Run("dump-size-changed-after-verification-refused", func(t *testing.T) {
		v9, dumpPath := f.verified(t)
		if err := os.WriteFile(dumpPath, []byte("mutated-after-verify"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, restoreErr := Restore(ctx, v9, []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, cfg); restoreErr == nil {
			t.Fatal("accepted size-mutated dump after verification")
		}
		if len(readLines(argLog)) != 0 {
			t.Fatal("pg_restore was invoked for size-mutated dump")
		}
	})

	t.Run("dump-same-size-hash-changed-after-verification-refused", func(t *testing.T) {
		v9, dumpPath := f.verified(t)
		mutated := bytes.Clone(f.dumpBytes)
		mutated[0] ^= 0xff
		if err := os.WriteFile(dumpPath, mutated, 0600); err != nil {
			t.Fatal(err)
		}
		if _, restoreErr := Restore(ctx, v9, []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, cfg); restoreErr == nil {
			t.Fatal("accepted same-size mutated dump after verification")
		}
		if len(readLines(argLog)) != 0 {
			t.Fatal("pg_restore was invoked for same-size mutated dump")
		}
	})

	t.Run("full-projection-and-cleanup", func(t *testing.T) {
		_ = os.Remove(dbLog)
		_ = os.Remove(argLog)
		v9, _ := f.verified(t)
		targets := []Target{
			{DocumentKey: "vn:vbpl:999", Anchor: "dieu-1"},
			{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"},
			{DocumentKey: "vn:vbpl:1", Anchor: "dieu-999"},
			{DocumentKey: "vn:vbpl:2", Anchor: "dieu-5"},
			{DocumentKey: "vn:vbpl:2", Anchor: "dieu-5/khoan-2"},
			{DocumentKey: "vn:vbpl:3", Anchor: "dieu-6"},
			{DocumentKey: "vn:vbpl:3", Anchor: "dieu-6/khoan-1"},
			{DocumentKey: "vn:vbpl:4", Anchor: "dieu-7"},
			{DocumentKey: "vn:vbpl:5", Anchor: "dieu-1"},
		}
		res, restoreErr := Restore(ctx, v9, targets, cfg)
		if restoreErr != nil {
			t.Fatalf("Restore: %v", restoreErr)
		}
		recorded := readLines(dbLog)
		if len(recorded) == 0 {
			t.Fatal("expected scratch database name from pg_restore")
		}
		for _, dumpArg := range readLines(argLog) {
			if !strings.HasPrefix(dumpArg, tempDir+string(filepath.Separator)) {
				t.Fatalf("pg_restore dump %q not under configured TempDir %q", dumpArg, tempDir)
			}
		}
		if leftovers, readErr := os.ReadDir(tempDir); readErr != nil || len(leftovers) != 0 {
			t.Fatalf("leftover files in TempDir: %v %v", leftovers, readErr)
		}
		assertNoLeakedScratchDatabases(t, f.admin, f.builder.Role, f.builder.Template, recorded)

		byKey := map[string]ProjectedTarget{}
		for _, pt := range res.Projection.Targets {
			byKey[pt.DocumentKey+"#"+pt.Anchor] = pt
		}

		plain := byKey["vn:vbpl:1#dieu-5"]
		if !plain.Document.Present || !plain.Present || plain.Document.NumberNorm != "01/2099" || plain.Document.TextSource != "source_tree" || !plain.Document.TextComplete || plain.Document.BaselineServed || plain.Document.EffectiveFrom == nil || *plain.Document.EffectiveFrom != "2099-01-01" {
			t.Fatalf("unexpected plain document/target: %+v", plain)
		}
		if plain.Text != "A plain reviewed duty." || plain.Heading != "Phạm vi" || plain.OwnText != "A plain reviewed duty." || plain.TargetAmbiguous || plain.AnchorAmbiguous || plain.OwnTextAmbiguous || plain.AnyAnchorAmbiguous() {
			t.Fatalf("unexpected plain text/flags: %+v", plain)
		}
		if len(plain.Ancestors) != 1 || plain.Ancestors[0] != (ProjectedAncestor{Anchor: "chuong-1", Heading: "Quy định chung", Ambiguous: false}) {
			t.Fatalf("unexpected plain ancestors: %+v", plain.Ancestors)
		}

		absentTarget := byKey["vn:vbpl:1#dieu-999"]
		if !absentTarget.Document.Present || absentTarget.Present {
			t.Fatalf("unexpected absent target: %+v", absentTarget)
		}

		absentDoc := byKey["vn:vbpl:999#dieu-1"]
		if absentDoc.Document.Present || absentDoc.Present {
			t.Fatalf("unexpected absent document: %+v", absentDoc)
		}

		ambigSelf := byKey["vn:vbpl:2#dieu-5"]
		if !ambigSelf.Present || !ambigSelf.TargetAmbiguous || !ambigSelf.AnchorAmbiguous || !ambigSelf.AnyAnchorAmbiguous() {
			t.Fatalf("expected ambiguous ~2 sibling on target: %+v", ambigSelf)
		}

		ambigAnc := byKey["vn:vbpl:2#dieu-5/khoan-2"]
		if !ambigAnc.Present || ambigAnc.TargetAmbiguous || len(ambigAnc.Ancestors) != 1 || !ambigAnc.Ancestors[0].Ambiguous || !ambigAnc.AnchorAmbiguous || !ambigAnc.AnyAnchorAmbiguous() {
			t.Fatalf("expected ambiguous ~2 sibling on ancestor: %+v", ambigAnc)
		}

		parent := byKey["vn:vbpl:3#dieu-6"]
		if !parent.Present || parent.OwnText != "Parent lead." || strings.Contains(parent.OwnText, "Child exclusive duty.") || parent.OwnTextAmbiguous {
			t.Fatalf("expected parent own text to exclude child text: %+v", parent)
		}

		child := byKey["vn:vbpl:3#dieu-6/khoan-1"]
		if !child.Present || child.OwnText != "Child exclusive duty." || child.OwnTextAmbiguous || len(child.Ancestors) != 1 || child.Ancestors[0].Heading != "Parent Heading" {
			t.Fatalf("unexpected child projection: %+v", child)
		}

		ambigOwn := byKey["vn:vbpl:4#dieu-7"]
		if !ambigOwn.Present || !ambigOwn.OwnTextAmbiguous {
			t.Fatalf("expected ambiguous own text reconstruction: %+v", ambigOwn)
		}

		baseline := byKey["vn:vbpl:5#dieu-1"]
		if !baseline.Document.Present || !baseline.Document.BaselineServed || baseline.Document.TextComplete || baseline.Present {
			t.Fatalf("unexpected baseline document: %+v", baseline)
		}

		encoded, encErr := MarshalProjection(res.Projection)
		if encErr != nil {
			t.Fatalf("MarshalProjection: %v", encErr)
		}
		decoded, decErr := ParseProjection(encoded)
		if decErr != nil {
			t.Fatalf("ParseProjection: %v", decErr)
		}
		if !reflect.DeepEqual(decoded, res.Projection) {
			t.Fatal("projection JSON round-trip mismatch")
		}
	})

	t.Run("scratch-db-cleaned-on-failure", func(t *testing.T) {
		_ = os.Remove(dbLog)
		mBytes, bundle, dumpFile, verify, _ := f.prepareForRel(t, 9, "20991231")
		mismatched, verifyErr := verifyOpened(ctx, "vn", "20991231", mBytes, bundle, dumpFile, verify)
		if verifyErr != nil {
			t.Fatalf("verifyOpened(mismatched rel): %v", verifyErr)
		}
		defer func() { _ = mismatched.Close() }()
		_, restoreErr := Restore(ctx, mismatched, []Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, cfg)
		if restoreErr == nil {
			t.Fatal("accepted mismatched release row")
		}
		if strings.Contains(restoreErr.Error(), "A plain reviewed duty.") {
			t.Fatalf("restore failure leaked law text: %v", restoreErr)
		}
		recorded := readLines(dbLog)
		if len(recorded) == 0 {
			t.Fatal("expected scratch database name from failing restore")
		}
		assertNoLeakedScratchDatabases(t, f.admin, f.builder.Role, f.builder.Template, recorded)
	})
}

//go:build integration && frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

func poolFixture(t *testing.T, renumber ...bool) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testpg.NewDatabase(t, "vector"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if err = schema.ApplyVersion(ctx, conn, schema.SchemaVersion, 1024); err != nil {
		t.Fatal(err)
	}
	//nolint:misspell // Match the schema column.
	statement := `INSERT INTO release(singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,framework_count,version_count,control_count,built_at) VALUES(true,'frameworks','20990101',2,'{}','{}','{}','{}','{}','{}','{}','{}',repeat('a',64),repeat('a',64),repeat('a',64),repeat('a',64),repeat('a',64),1,1,2,now());
 INSERT INTO framework VALUES (1,'alpha','Invented','Invented','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (1,'alpha','1','en','free','invented','2099-01-01',1);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES (1,1,1,'A','A','control','One','active'),(2,1,2,'B','B','control','Two','active');
 INSERT INTO control_text VALUES(1,'One','Invented','{}','{}');
 INSERT INTO body_chunk VALUES(1,1,1,0,'Invented',repeat('a',64),1,array_prepend(0::real,array_fill(1::real,ARRAY[1023]))::vector);
 INSERT INTO body_posting VALUES(1,1,'invented',1);`
	if len(renumber) > 0 && renumber[0] {
		statement = strings.NewReplacer("framework VALUES (1,", "framework VALUES (101,", "VALUES (1,'alpha','1'", "VALUES (101,'alpha','1'", "VALUES (1,1,1,'A'", "VALUES (101,101,1,'A'", "(2,1,2,'B'", "(102,101,2,'B'", "control_text VALUES(1,", "control_text VALUES(101,", "body_chunk VALUES(1,1,1,", "body_chunk VALUES(101,101,101,", "body_posting VALUES(1,1,", "body_posting VALUES(101,101,").Replace(statement)
	}
	_, err = conn.Exec(ctx, statement)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestPoolSnapshot_SchemaCoverage(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	compared := strings.Fields(`framework.code framework.name framework.publisher framework.aliases
	framework_version.framework_code framework_version.version framework_version.language framework_version.access framework_version.licence_kind framework_version.licence_url framework_version.released framework_version.ordinal
	source_file.name source_file.role source_file.sha256 source_file.size source_file.licence_kind source_file.text_source source_file.text_complete
	quality_gap.kind quality_gap.class quality_gap.subject quality_gap.detail quality_gap.blocks
	control.ordinal control.citation control.citation_norm control.kind control.title control.status
	control_text.title_original control_text.body control_text.notes control_text.tables
	body_chunk.ordinal body_chunk.content body_chunk.input_sha256 body_chunk.token_count body_chunk.embedding
	public_chunk.content public_chunk.input_sha256 public_chunk.token_count public_chunk.embedding
	body_posting.token body_posting.tf public_posting.token public_posting.tf
	mapping_law_basis.country mapping_law_basis.rel
	control_mapping.kind control_mapping.from_code control_mapping.from_version control_mapping.from_citation control_mapping.to_code control_mapping.to_version control_mapping.to_citation control_mapping.law_country control_mapping.law_document_key control_mapping.law_anchor control_mapping.relation control_mapping.source control_mapping.resolved
	mapping_evidence.kind mapping_evidence.evidence mapping_evidence.text_source`)
	identity := strings.Fields(`framework.id framework_version.id framework_version.supersedes_id framework_version.amends_id source_file.id source_file.version_id quality_gap.version_id control.id control.version_id control.parent_id control.supersedes_id control.amends_id control_text.control_id body_chunk.id body_chunk.version_id body_chunk.control_id public_chunk.id public_chunk.version_id public_chunk.control_id body_posting.version_id body_posting.chunk_id public_posting.version_id public_posting.chunk_id control_mapping.id control_mapping.from_version_id control_mapping.to_version_id mapping_evidence.mapping_id mapping_evidence.licensed_version_ids`)
	binding := strings.Fields(`release.singleton release.kind release.rel release.schema_version release.dense_recipe release.chunk_recipe release.lexical_recipe release.retrieval_recipe release.snapshot_recipe release.parse_recipe release.relate_recipe release.embed_recipe release.snapshot_input_hash release.parse_input_hash release.relate_input_hash release.chunk_input_hash release.embed_input_hash release.framework_count release.version_count release.control_count release.built_at release.versions_sealed`)
	classified := map[string]bool{}
	for _, group := range [][]string{compared, identity, binding} {
		for _, name := range group {
			if classified[name] {
				t.Fatalf("duplicate classification %s", name)
			}
			classified[name] = true
		}
	}
	rows, err := db.Query(ctx, `SELECT c.table_name,c.column_name FROM information_schema.columns c JOIN information_schema.tables t ON t.table_schema=c.table_schema AND t.table_name=c.table_name WHERE c.table_schema=current_schema() AND t.table_type='BASE TABLE' ORDER BY c.table_name,c.ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		name := table + "." + column
		if !classified[name] {
			t.Errorf("unclassified column %s", name)
		}
		delete(classified, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for name := range classified {
		t.Errorf("missing column %s", name)
	}
}

func TestPoolSnapshot_DuplicatePosting(t *testing.T) {
	ctx := context.Background()
	for _, sql := range []string{
		`ALTER TABLE body_posting DROP CONSTRAINT body_posting_pkey; INSERT INTO body_posting VALUES (1,1,'invented',1)`,
		`INSERT INTO public_chunk VALUES (1,1,1,'Invented',repeat('a',64),1,array_fill(1::real,ARRAY[1024])::vector); INSERT INTO public_posting VALUES (1,1,'invented',1); ALTER TABLE public_posting DROP CONSTRAINT public_posting_pkey; INSERT INTO public_posting VALUES (1,1,'invented',1)`,
	} {
		db := poolFixture(t)
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
		snapshot, err := ReadPoolSnapshot(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if got := ComparePools(snapshot, snapshot, nil); got != PoolChunk {
			t.Fatalf("got %q want chunk", got)
		}
	}
}

func TestPoolSnapshot_DateStyle(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	//nolint:misspell // Match the schema column.
	if _, err := db.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,'alpha','2','en','free','invented','2098-12-01',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `SET DateStyle = 'ISO, YMD'`); err != nil {
		t.Fatal(err)
	}
	old, err := ReadPoolSnapshot(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `SET DateStyle = 'SQL, MDY'`); err != nil {
		t.Fatal(err)
	}
	next, err := ReadPoolSnapshot(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if old.Versions[0].Released != next.Versions[0].Released {
		t.Fatalf("date changed with DateStyle: %q != %q", old.Versions[0].Released, next.Versions[0].Released)
	}
	if got := ComparePools(old, next, nil); got != "" {
		t.Fatalf("DateStyle changed snapshot: %q", got)
	}
}

func TestPoolSnapshot_DuplicateMapping(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	_, err := db.Exec(ctx, `DROP INDEX control_mapping_law_key; INSERT INTO mapping_law_basis VALUES('vn','20990101'); INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved) VALUES (1,'control_law','alpha','1','A','vn','vn:invented','article-1','related','invented',1,true),(2,'control_law','alpha','1','A','vn','vn:invented','article-1','related','invented',1,true)`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ReadPoolSnapshot(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(snapshot, snapshot, nil); got != PoolControl {
		t.Fatalf("duplicate mapping: %q", got)
	}
}

func TestPoolSnapshot_EvidenceRenumbering(t *testing.T) {
	ctx := context.Background()
	var snapshots []PoolSnapshot
	for _, ids := range [][2]int{{2, 3}, {3, 2}} {
		db := poolFixture(t)
		//nolint:misspell // Match the schema column.
		query := fmt.Sprintf(`INSERT INTO framework VALUES(2,'beta','Beta','Invented','{}'),(3,'gamma','Gamma','Invented','{}'); INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(%d,'beta','1','en','licensed','invented','2099-01-01',1),(%d,'gamma','1','en','licensed','invented','2099-01-01',1); INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,%d,1,'B','B','control','Beta','active'); INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES(1,'cross_version','alpha','1','A','beta','1','B','related','invented',1,%d,true); UPDATE release SET versions_sealed=true; INSERT INTO mapping_evidence VALUES(1,'cross_version','evidence',ARRAY[2,3]::bigint[],NULL)`, ids[0], ids[1], ids[0], ids[0])
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
		snapshot, err := ReadPoolSnapshot(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, snapshot)
	}
	if got := ComparePools(snapshots[0], snapshots[1], nil); got != "" {
		t.Fatalf("renumbering changed evidence: %q", got)
	}
}

func TestPoolSnapshot_EntrantMapping(t *testing.T) {
	ctx := context.Background()
	oldDB, nextDB := poolFixture(t), poolFixture(t)
	//nolint:misspell // Match the schema column.
	setup := []struct {
		db  *pgx.Conn
		sql string
	}{
		{oldDB, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,resolved) VALUES(1,'cross_version','alpha','1','A','beta','1','b','related','invented',1,false); INSERT INTO quality_gap VALUES('mapping_unresolved','public',1,'A','1',false); UPDATE release SET versions_sealed=true; INSERT INTO mapping_evidence VALUES(1,'cross_version','old evidence','{}',NULL)`},
		{nextDB, `INSERT INTO framework VALUES(2,'beta','Invented','Invented','{}'); INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(2,'beta','1','en','licensed','invented','2099-01-02',1); INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,2,1,'B','B','control','New','active'); INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES(1,'cross_version','alpha','1','A','beta','1','B','related','invented',1,2,true); UPDATE release SET versions_sealed=true; INSERT INTO mapping_evidence VALUES(1,'cross_version','new evidence',ARRAY[2]::bigint[],NULL)`},
	}
	for _, fixture := range setup {
		if _, err := fixture.db.Exec(ctx, fixture.sql); err != nil {
			t.Fatal(err)
		}
	}
	old, err := ReadPoolSnapshot(ctx, oldDB)
	if err != nil {
		t.Fatal(err)
	}
	next, err := ReadPoolSnapshot(ctx, nextDB)
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(old, next, []VersionKey{{Code: "beta", Version: "1"}}); got != "" {
		t.Fatalf("entrant mapping: %q", got)
	}
	row := PoolRow{Version: 1, Release: "20990101", Bindings: map[string]PoolBinding{"dump": {Size: 1, SHA256: strings.Repeat("a", 64)}}, Membership: []VersionKey{{Code: "alpha", Version: "1"}, {Code: "beta", Version: "1"}}, RuntimeDeltas: []PoolRuntimeDelta{}, Snapshot: next}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodePoolRow(strings.NewReader(string(encoded))); err != nil {
		t.Fatalf("snapshot row: %v", err)
	}
	if _, err = nextDB.Exec(ctx, `UPDATE mapping_evidence SET evidence='changed'`); err != nil {
		t.Fatal(err)
	}
	changed, err := ReadPoolSnapshot(ctx, nextDB)
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(next, changed, nil); got != PoolControl {
		t.Fatalf("changed evidence: %q", got)
	}
}

func TestPoolSnapshot_Databases(t *testing.T) {
	cases := []struct {
		name, sql string
		entrants  []VersionKey
		want      PoolCode
	}{
		{"equal", "", nil, ""},
		{"source file", `INSERT INTO source_file VALUES (1,1,'source','text',repeat('a',64),1,'invented','structured',true)`, nil, PoolMembership},
		{"orphan framework", `INSERT INTO framework VALUES (2,'beta','Invented','Invented','{}')`, nil, PoolMembership},
		{"quality gap", `INSERT INTO quality_gap VALUES ('title_missing','public',1,'A','1',true)`, nil, PoolMembership},
		{"duplicate", `ALTER TABLE body_chunk DROP CONSTRAINT body_chunk_control_ordinal_key; INSERT INTO body_chunk VALUES(2,1,1,0,'Invented',repeat('a',64),1,array_prepend(0::real,array_fill(1::real,ARRAY[1023]))::vector)`, nil, PoolChunk},
		//nolint:misspell // Match the schema column.
		{"entrant with old mutation", `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,'alpha','2','en','free','invented','2099-01-02',2); INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,2,1,'C','C','control','New','active'); INSERT INTO body_chunk VALUES(2,2,3,0,'New',repeat('b',64),1,array_fill(1::real,ARRAY[1024])::vector); INSERT INTO body_posting VALUES(2,2,'new',1); UPDATE body_posting SET tf=2 WHERE version_id=1`, []VersionKey{{Code: "alpha", Version: "2"}}, PoolChunk},
		{"duplicate posting", `ALTER TABLE body_posting DROP CONSTRAINT body_posting_pkey; INSERT INTO body_posting VALUES (1,1,'invented',1)`, nil, PoolChunk},
		//nolint:misspell // Match the schema column.
		{"wrong mapping resolution", `INSERT INTO framework VALUES(2,'beta','Beta','Invented','{}'); INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(2,'beta','1','en','free','invented','2099-01-01',1); INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,2,1,'B','B','control','Beta','active'); INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,resolved) VALUES(1,'cross_version','alpha','1','A','beta','1','B','related','invented',1,false); INSERT INTO quality_gap VALUES('mapping_unresolved','public',1,'A','1',false)`, []VersionKey{{Code: "beta", Version: "1"}}, PoolControl},
		{"unresolved gap missing", `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,resolved) VALUES(1,'cross_version','alpha','1','A','beta','1','B','related','invented',1,false)`, nil, PoolMembership},
		{"law basis", `INSERT INTO mapping_law_basis VALUES ('vn','20990101')`, nil, PoolControl},
		{"control mapping", `INSERT INTO mapping_law_basis VALUES ('vn','20990101'); INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved) VALUES (1,'control_law','alpha','1','A','vn','vn:invented','article-1','related','invented',1,true)`, nil, PoolControl},
		{"citation norm", `ALTER TABLE control DROP CONSTRAINT control_citation_norm_check; UPDATE control SET citation_norm='changed' WHERE id=1`, nil, PoolControl},
		{"control text", `UPDATE control_text SET body='changed'`, nil, PoolControl},
		{"control order", `UPDATE control SET ordinal=3 WHERE id=1; UPDATE control SET ordinal=1 WHERE id=2; UPDATE control SET ordinal=2 WHERE id=1`, nil, PoolControl},
		{"chunk ordinal", `UPDATE body_chunk SET ordinal=1`, nil, PoolChunk},
		{"posting", `UPDATE body_posting SET tf=2`, nil, PoolChunk},
		{"vector bit", `UPDATE body_chunk SET embedding=array_prepend(0::real,array_prepend(1.0000001::real,array_fill(1::real,ARRAY[1022])))::vector`, nil, PoolVector},
		{"negative zero", `UPDATE body_chunk SET embedding=('[-0,'||repeat('1,',1022)||'1]')::vector`, nil, PoolVector},
		{"missing version", `DELETE FROM body_posting; DELETE FROM body_chunk; DELETE FROM control_text; DELETE FROM control; ALTER TABLE framework_version DISABLE TRIGGER framework_version_immutable; DELETE FROM framework_version`, nil, PoolMembership},
		//nolint:misspell // Match the schema column.
		{"undeclared", `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,'alpha','2','en','free','invented','2099-01-02',2)`, nil, PoolMembership},
		//nolint:misspell // Match the schema column.
		{"declared", `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,'alpha','2','en','free','invented','2099-01-02',2); INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,2,1,'C','C','control','New','active')`, []VersionKey{{Code: "alpha", Version: "2"}}, ""},
	}
	ctx := context.Background()
	oldDB := poolFixture(t)
	old, err := ReadPoolSnapshot(ctx, oldDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := poolFixture(t, tc.name == "equal")
			if tc.sql != "" {
				if _, err := db.Exec(ctx, tc.sql); err != nil {
					t.Fatal(err)
				}
			}
			got, err := ReadPoolSnapshot(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			if code := ComparePools(old, got, tc.entrants); code != tc.want {
				t.Fatalf("got %q want %q", code, tc.want)
			}
		})
	}
}

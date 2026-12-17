//go:build integration && frameworksproof

package proof

import (
	"context"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

func poolFixture(t *testing.T) *pgx.Conn {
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
	_, err = conn.Exec(ctx, `INSERT INTO release(singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,framework_count,version_count,control_count,built_at) VALUES(true,'frameworks','20990101',2,'{}','{}','{}','{}','{}','{}','{}','{}',repeat('a',64),repeat('a',64),repeat('a',64),repeat('a',64),repeat('a',64),1,1,2,now());
 INSERT INTO framework VALUES (1,'alpha','Invented','Invented','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (1,'alpha','1','en','free','invented','2099-01-01',1);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES (1,1,1,'A','A','control','One','active'),(2,1,2,'B','B','control','Two','active');
 INSERT INTO control_text VALUES(1,'One','Invented','{}','{}');
 INSERT INTO body_chunk VALUES(1,1,1,0,'Invented',repeat('a',64),1,array_prepend(0::real,array_fill(1::real,ARRAY[1023]))::vector);
 INSERT INTO body_posting VALUES(1,1,'invented',1);`)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestPoolSnapshot_Databases(t *testing.T) {
	cases := []struct {
		name, sql string
		entrants  []VersionKey
		want      PoolCode
	}{
		{"equal", "", nil, ""},
		{"duplicate", `ALTER TABLE body_chunk DROP CONSTRAINT body_chunk_control_ordinal_key; INSERT INTO body_chunk VALUES(2,1,1,0,'Invented',repeat('a',64),1,array_prepend(0::real,array_fill(1::real,ARRAY[1023]))::vector)`, nil, PoolChunk},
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
			db := poolFixture(t)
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

//go:build integration && frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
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
	if _, err = conn.Exec(ctx, testfixture.UpdateRecipes, testfixture.RecipeFixture(t, "parse", steprecipe.ParseVersion).Columns()...); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `UPDATE release SET versions_sealed=true; ALTER TABLE framework_version DISABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestPoolProjectionIgnoresOrderingOnlyColumns(t *testing.T) {
	query := `SELECT (SELECT jsonb_agg(jsonb_build_array(p.token,p.tf) ORDER BY p.token) FROM body_posting p WHERE p.chunk_id=b.id), (SELECT count(DISTINCT p.token) FROM body_posting p WHERE p.chunk_id=b.id) FROM body_chunk b`
	if !poolProjectionColumns(query)["body_posting.token"] {
		t.Fatal("original posting token missing")
	}
	query = strings.Replace(query, "p.token,p.tf", "p.tf", 1)
	if poolProjectionColumns(query)["body_posting.token"] {
		t.Fatal("ordering-only token remains classified")
	}
}

func TestPoolProjectionDetectsMissingOrdinaryGapColumn(t *testing.T) {
	if !poolReaderProjections(t, "")["ordinary-gap"]["quality_gap.blocks"] {
		t.Fatal("gap projection missing")
	}
	mutated := poolReaderProjections(t, "ordinary-gap")
	if !mutated["unresolved-gap"]["quality_gap.blocks"] {
		t.Fatal("unresolved gap projection missing")
	}
	if mutated["ordinary-gap"]["quality_gap.blocks"] {
		t.Fatal("removed ordinary gap column remains classified")
	}
}

func TestPoolProjectionDetectsMissingColumn(t *testing.T) {
	if !poolReaderProjections(t, "")["source"]["source_file.text_complete"] {
		t.Fatal("original projection missing")
	}
	if poolReaderProjections(t, "source")["source"]["source_file.text_complete"] {
		t.Fatal("removed projection remains classified")
	}
}

func poolProjectionColumns(query string) map[string]bool {
	aliases := regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+(framework|framework_version|source_file|quality_gap|control|control_text|body_chunk|body_posting|public_chunk|public_posting|mapping_law_basis|control_mapping|mapping_evidence)\s+([a-z][a-z0-9_]*)\b`)
	refs := regexp.MustCompile(`\b([a-z][a-z0-9_]*)\.([a-z][a-z0-9_]*)\b`)
	out := map[string]bool{}
	for _, branch := range strings.Split(query, " UNION ALL ") {
		tables := map[string]string{}
		for _, match := range aliases.FindAllStringSubmatch(branch, -1) {
			tables[match[2]] = match[1]
		}
		depth := 0
		quote := byte(0)
		end := -1
		lastComma := -1
		for i := 0; i+4 < len(branch); i++ {
			ch := branch[i]
			if quote != 0 {
				if ch == quote {
					if i+1 < len(branch) && branch[i+1] == quote {
						i++
					} else {
						quote = 0
					}
				}
				continue
			}
			if ch == '\'' || ch == '"' {
				quote = ch
				continue
			}
			if ch == '(' {
				depth++
			}
			if ch == ')' {
				depth--
			}
			if depth == 0 && ch == ',' {
				lastComma = i
			}
			if depth == 0 && i > 0 && unicode.IsSpace(rune(branch[i-1])) && strings.EqualFold(branch[i:i+4], "FROM") && unicode.IsSpace(rune(branch[i+4])) {
				end = i
				break
			}
		}
		if end < 0 {
			continue
		}
		if (strings.Contains(branch, "FROM body_chunk b") || strings.Contains(branch, "FROM public_chunk b")) && lastComma >= 0 {
			end = lastComma
		}
		for _, match := range refs.FindAllStringSubmatch(poolOnlyProjectedExpressions(branch[:end]), -1) {
			if table, ok := tables[match[1]]; ok {
				out[table+"."+match[2]] = true
			}
		}
	}
	return out
}

func poolOnlyProjectedExpressions(projection string) string {
	out := []byte(projection)
	depth, skipDepth := 0, -1
	quote := byte(0)
	for i := 0; i < len(projection); i++ {
		ch := projection[i]
		if skipDepth >= 0 {
			out[i] = ' '
		}
		if quote != 0 {
			if ch == quote {
				if i+1 < len(projection) && projection[i+1] == quote {
					i++
					if skipDepth >= 0 {
						out[i] = ' '
					}
				} else {
					quote = 0
				}
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch == '(' {
			depth++
			continue
		}
		if ch == ')' {
			depth--
			if skipDepth >= 0 && depth < skipDepth {
				skipDepth = -1
			}
			continue
		}
		if skipDepth >= 0 || i == 0 || !unicode.IsSpace(rune(projection[i-1])) {
			continue
		}
		for _, keyword := range []string{"FROM", "ORDER BY"} {
			end := i + len(keyword)
			if end < len(projection) && strings.EqualFold(projection[i:end], keyword) && unicode.IsSpace(rune(projection[end])) {
				skipDepth = depth
				out[i] = ' '
				break
			}
		}
	}
	return string(out)
}

func poolReaderProjections(t *testing.T, mutate string) map[string]map[string]bool {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller path unavailable")
	}
	node, err := parser.ParseFile(token.NewFileSet(), filepath.Join(filepath.Dir(file), "pools_read.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{}
	mutations := 0
	ast.Inspect(node, func(n ast.Node) bool {
		literal, ok := n.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		query, err := strconv.Unquote(literal.Value)
		if err != nil || !strings.HasPrefix(query, "SELECT ") {
			return true
		}
		if mutate == "source" && strings.Contains(query, "FROM source_file s") && strings.Contains(query, ",s.text_complete") {
			query = strings.Replace(query, ",s.text_complete", "", 1)
			mutations++
		}
		if mutate == "ordinary-gap" && strings.Contains(query, "WHERE g.kind <> 'mapping_unresolved'") {
			query = strings.Replace(query, ",g.blocks", "", 1)
			mutations++
		}
		for _, branch := range strings.Split(query, " UNION ALL ") {
			kind := poolProjectionKind(branch)
			if kind == "" {
				continue
			}
			if out[kind] == nil {
				out[kind] = map[string]bool{}
			}
			for column := range poolProjectionColumns(branch) {
				out[kind][column] = true
			}
		}
		return true
	})
	if mutate != "" && mutations != 1 {
		t.Fatalf("mutated %d source queries", mutations)
	}
	return out
}

func poolProjectionKind(query string) string {
	switch {
	case strings.Contains(query, "FROM body_chunk b"):
		return "body"
	case strings.Contains(query, "FROM public_chunk b"):
		return "public"
	case strings.Contains(query, "jsonb_build_array('source_file'"):
		return "source"
	case strings.Contains(query, "jsonb_build_array('quality_gap'"):
		return "ordinary-gap"
	case strings.Contains(query, "WHERE g.kind='mapping_unresolved'"):
		return "unresolved-gap"
	case strings.Contains(query, "FROM framework_version v JOIN framework f"):
		return "version"
	case strings.Contains(query, "FROM framework f"):
		return "framework"
	case strings.Contains(query, "FROM mapping_law_basis lb"):
		return "law-basis"
	case strings.Contains(query, "FROM control c JOIN framework_version v"):
		return "control"
	case strings.Contains(query, "FROM control_mapping m LEFT JOIN mapping_evidence e"):
		return "mapping"
	default:
		return ""
	}
}

func TestPoolSnapshot_SchemaCoverage(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	projections := poolReaderProjections(t, "")
	classified := map[string]bool{}
	for _, columns := range projections {
		for name := range columns {
			classified[name] = true
		}
	}
	kindTables := map[string][]string{
		"framework": {"framework"}, "version": {"framework_version"}, "source": {"source_file"},
		"ordinary-gap": {"quality_gap"}, "unresolved-gap": {"quality_gap"}, "control": {"control", "control_text"},
		"body": {"body_chunk", "body_posting"}, "public": {"public_chunk", "public_posting"},
		"law-basis": {"mapping_law_basis"}, "mapping": {"control_mapping", "mapping_evidence"},
	}
	identity := strings.Fields(`framework.id framework_version.id framework_version.supersedes_id framework_version.amends_id source_file.id source_file.version_id quality_gap.version_id control.id control.version_id control.parent_id control.supersedes_id control.amends_id control_text.control_id body_chunk.id body_chunk.version_id body_chunk.control_id public_chunk.id public_chunk.version_id public_chunk.control_id body_posting.version_id body_posting.chunk_id public_posting.version_id public_posting.chunk_id control_mapping.id control_mapping.from_version_id control_mapping.to_version_id mapping_evidence.mapping_id mapping_evidence.licensed_version_ids`)
	binding := strings.Fields(`release.singleton release.kind release.rel release.schema_version release.dense_recipe release.chunk_recipe release.lexical_recipe release.retrieval_recipe release.snapshot_recipe release.parse_recipe release.relate_recipe release.embed_recipe release.snapshot_input_hash release.parse_input_hash release.relate_input_hash release.chunk_input_hash release.embed_input_hash release.framework_count release.version_count release.control_count release.built_at release.versions_sealed`)
	identitySet := map[string]bool{}
	for _, name := range identity {
		identitySet[name] = true
		delete(classified, name)
	}
	for _, group := range [][]string{identity, binding} {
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
		for kind, tables := range kindTables {
			for _, owned := range tables {
				if table == owned && !identitySet[name] && !projections[kind][name] {
					t.Errorf("%s projection missing %s", kind, name)
				}
			}
		}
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
		snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
		if err != nil {
			t.Fatal(err)
		}
		if got := ComparePools(snapshot, snapshot, nil); got != PoolChunk {
			t.Fatalf("got %q want chunk", got)
		}
	}
}

func TestPoolSnapshot_DateTimezone(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, values string
		want         map[string]string
	}{
		{"skipped day", `(2,'alpha','2','en','free','invented','2011-12-30',1),(3,'alpha','3','en','free','invented','2011-12-31',1)`, map[string]string{"1": "36160", "2": "4381", "3": "4382"}},
		{"large year", `(2,'alpha','2','en','free','invented','300000-01-01',1)`, map[string]string{"1": "36160", "2": "108842265"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := poolFixture(t)
			//nolint:misspell // Match the schema column.
			query := `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES ` + tc.values
			if _, err := db.Exec(ctx, query); err != nil {
				t.Fatal(err)
			}
			snapshots := map[string]PoolSnapshot{}
			for _, zone := range []string{"Pacific/Apia", "UTC"} {
				if _, err := db.Exec(ctx, `SELECT pg_catalog.set_config('TimeZone',$1,false)`, zone); err != nil {
					t.Fatal(err)
				}
				snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
				if err != nil {
					t.Fatalf("%s: %v", zone, err)
				}
				got := map[string]string{}
				for _, version := range snapshot.Versions {
					got[version.Key.Version] = version.Released
				}
				if fmt.Sprint(got) != fmt.Sprint(tc.want) {
					t.Fatalf("%s: date keys %v want %v", zone, got, tc.want)
				}
				snapshots[zone] = snapshot
			}
			if got := ComparePools(snapshots["UTC"], snapshots["Pacific/Apia"], nil); got != "" {
				t.Fatalf("timezone changed snapshot: %q", got)
			}
		})
	}
}

func TestPoolSnapshot_DateStyle(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	//nolint:misspell // Match the schema column.
	if _, err := db.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,'alpha','2','en','free','invented','2098-12-01',1),(3,'alpha','3','en','free','invented','-infinity',1),(4,'alpha','4','en','free','invented','0001-01-01 BC',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `SET DateStyle = 'ISO, YMD'`); err != nil {
		t.Fatal(err)
	}
	old, err := ReadPoolSnapshot(ctx, db, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `SET DateStyle = 'SQL, MDY'`); err != nil {
		t.Fatal(err)
	}
	next, err := ReadPoolSnapshot(ctx, db, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range old.Versions {
		if version.Key.Version == "3" && version.Released != "-infinity" {
			t.Fatalf("undated key: %q", version.Released)
		}
		if version.Key.Version == "4" && version.Released != "-730485" {
			t.Fatalf("BC date key: %q", version.Released)
		}
		if version.Key.Version != "3" && !poolDateLess("-infinity", version.Released) {
			t.Fatalf("undated key sorted after %q", version.Released)
		}
	}
	if old.Versions[0].Released != next.Versions[0].Released {
		t.Fatalf("date changed with DateStyle: %q != %q", old.Versions[0].Released, next.Versions[0].Released)
	}
	config := db.Config().Copy()
	config.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	simple, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := simple.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if _, err = simple.Exec(ctx, `SET DateStyle = 'SQL, MDY'`); err != nil {
		t.Fatal(err)
	}
	simpleSnapshot, err := ReadPoolSnapshot(ctx, simple, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(old, simpleSnapshot, nil); got != "" {
		t.Fatalf("simple protocol changed snapshot: %q", got)
	}
	if got := ComparePools(old, next, nil); got != "" {
		t.Fatalf("DateStyle changed snapshot: %q", got)
	}
}

func TestPoolSnapshot_OrphanOwnerOutsideRoster(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	_, err := db.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,resolved) VALUES (1,'cross_version','alpha','1','A','beta','1','B','related','invented',1,false); ALTER TABLE framework_version DROP CONSTRAINT framework_version_framework_fkey; DELETE FROM framework WHERE code='alpha'`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(snapshot, snapshot, nil); !snapshot.InvalidOwners || got != PoolMembership {
		t.Fatalf("owner outside roster: %q", got)
	}
}

func TestPoolSnapshot_OrphanOwners(t *testing.T) {
	ctx := context.Background()
	for _, sql := range []string{
		`ALTER TABLE source_file DROP CONSTRAINT source_file_version_fkey; INSERT INTO source_file VALUES (1,999,'source','text',repeat('a',64),1,'invented','structured',true)`,
		`ALTER TABLE quality_gap DROP CONSTRAINT quality_gap_version_fkey; INSERT INTO quality_gap VALUES ('title_missing','public',999,'A','1',true)`,
		`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,resolved) VALUES (1,'cross_version','missing','1','A','beta','1','B','related','invented',false)`,
		`ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_mapping_fkey; UPDATE release SET versions_sealed=true; INSERT INTO mapping_evidence VALUES (999,'cross_version','invented','{}',NULL)`,
	} {
		db := poolFixture(t)
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
		snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
		if err != nil {
			t.Fatal(err)
		}
		if got := ComparePools(snapshot, snapshot, nil); !snapshot.InvalidOwners || got != PoolMembership {
			t.Fatalf("orphan owner: %q", got)
		}
		if len(snapshot.Versions) != 1 || len(snapshot.Controls) != 2 || len(snapshot.Chunks) != 1 {
			t.Fatal("orphan owner left the snapshot incomplete")
		}
	}
}

func TestPoolSnapshot_MissingEndpointReference(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	_, err := db.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,resolved) VALUES (1,'cross_version','alpha','1','A','beta','1','B','related','invented',false); INSERT INTO quality_gap VALUES ('mapping_unresolved','public',1,'A','1',false)`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(snapshot, snapshot, nil); got != PoolControl {
		t.Fatalf("missing endpoint reference: %q", got)
	}
}

func TestPoolSnapshot_DuplicateMapping(t *testing.T) {
	ctx := context.Background()
	db := poolFixture(t)
	_, err := db.Exec(ctx, `DROP INDEX control_mapping_law_key; INSERT INTO mapping_law_basis VALUES('vn','20990101'); INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved) VALUES (1,'control_law','alpha','1','A','vn','vn:invented','article-1','related','invented',1,true),(2,'control_law','alpha','1','A','vn','vn:invented','article-1','related','invented',1,true)`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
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
		snapshot, err := ReadPoolSnapshot(ctx, db, parse.Default())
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
	old, err := ReadPoolSnapshot(ctx, oldDB, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	next, err := ReadPoolSnapshot(ctx, nextDB, parse.Default())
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
	changed, err := ReadPoolSnapshot(ctx, nextDB, parse.Default())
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
		{"entrant with chunks", `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,'alpha','2','en','free','invented','2099-01-02',2); INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,2,1,'C','C','control','New','active'); INSERT INTO body_chunk VALUES(2,2,3,0,'New',repeat('b',64),1,array_fill(1::real,ARRAY[1024])::vector); INSERT INTO body_posting VALUES(2,2,'new',1)`, []VersionKey{{Code: "alpha", Version: "2"}}, ""},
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
	old, err := ReadPoolSnapshot(ctx, oldDB, parse.Default())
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
			got, err := ReadPoolSnapshot(ctx, db, parse.Default())
			if err != nil {
				t.Fatal(err)
			}
			if code := ComparePools(old, got, tc.entrants); code != tc.want {
				t.Fatalf("got %q want %q", code, tc.want)
			}
		})
	}
}

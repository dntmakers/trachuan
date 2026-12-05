//go:build integration

package checkpoint

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRestore_CheckpointResolvesPredecessorEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := testdb.New(t)
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	artifacts := artifact.Store{Root: t.TempDir()}
	const predecessorRel = "20990111_1"
	const successorRel = "20990111_2"
	reportHash := strings.Repeat("a", 64)
	findings := fmt.Sprintf(`{"schema":2,"bindings":{"rel":%q,"report_sha256":"sha256:%s"}}`, predecessorRel, reportHash)
	identity := fmt.Sprintf(`{"schema":1,"bindings":{"rel":%q,"dump_sha256":"sha256:x","build_artifact_sha256":"sha256:y","report_sha256":"sha256:%s"}}`, predecessorRel, reportHash)
	evidence, err := artifacts.Publish(ctx, "evidence", strings.Repeat("b", 64), strings.Repeat("c", 64), func(dir string) error {
		evidenceErr := os.WriteFile(filepath.Join(dir, "findings.json"), []byte(findings), 0600)
		if evidenceErr != nil {
			return evidenceErr
		}
		return os.WriteFile(filepath.Join(dir, "identity.jsonl"), []byte(identity+"\n"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn','20990111_1','evaluated',1,$1)`,
		`INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn','20990111_2','running',1,$1)`,
	} {
		snapshot := `{"PreviousReport":{"sha256":"` + reportHash + `"}}`
		if _, insertErr := db.Exec(ctx, query, snapshot); insertErr != nil {
			t.Fatal(insertErr)
		}
	}
	if _, insertErr := db.Exec(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('evidence',$1,$2,$3,$4,$5)`, "vn/"+predecessorRel, strings.Repeat("d", 64), strings.Repeat("e", 64), evidence.Path, evidence.SHA256); insertErr != nil {
		t.Fatal(insertErr)
	}
	if _, insertErr := db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,artifact_id) SELECT id,'evidence','vn/' || rel,'done',0,1,(SELECT id FROM artifact WHERE path=$1) FROM run WHERE rel=$2`, evidence.Path, predecessorRel); insertErr != nil {
		t.Fatal(insertErr)
	}
	pgDump := os.Getenv("CORPUS_PG_DUMP")
	if pgDump == "" {
		pgDump = "pg_dump"
	}
	pgDump, err = exec.LookPath(pgDump)
	if err != nil {
		t.Fatal("locate pg_dump:", err)
	}
	taker := Taker{Config: Config{Dir: t.TempDir(), ArtifactsRoot: artifacts.Root, DatabaseURL: url, PgDump: pgDump, Keep: 3}, Dumper: PgDump{Path: pgDump}}
	checkpointDir, err := taker.Take(ctx, "vn-20990111_2", 1, "evidence")
	if err != nil {
		t.Fatal(err)
	}
	targetURL := testdb.NewEmpty(t)
	target, err := pgxpool.New(ctx, targetURL)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	pgRestore := os.Getenv("CORPUS_PG_RESTORE")
	if pgRestore == "" {
		pgRestore = "pg_restore"
	}
	pgRestore, err = exec.LookPath(pgRestore)
	if err != nil {
		t.Fatal("locate pg_restore:", err)
	}
	restoreErr := exec.CommandContext(ctx, pgRestore, "--dbname", targetURL, filepath.Join(checkpointDir, "workshop.dump")).Run()
	if restoreErr != nil {
		t.Fatalf("restore checkpoint dump: %v", restoreErr)
	}
	q := store.New(target)
	successor, err := q.GetRun(ctx, store.GetRunParams{Country: "vn", Rel: successorRel})
	if err != nil {
		t.Fatal(err)
	}
	var successorSnapshot stage.Snapshot
	decodeErr := json.Unmarshal(successor.Snapshot, &successorSnapshot)
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if successorSnapshot.PreviousReport == nil {
		t.Fatal("restored successor run has no previous report reference")
	}
	_, err = releasechange.ResolvePredecessor(ctx, q, artifact.Store{Root: filepath.Join(taker.Config.Dir, "artifacts")}, stage.Run{ID: successor.ID, Country: successor.Country, Rel: successor.Rel}, *successorSnapshot.PreviousReport, predecessorRel)
	if err != nil {
		t.Fatalf("resolve predecessor evidence after restore: %v", err)
	}
}

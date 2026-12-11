//go:build integration

package classify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5/pgxpool"
)

func submissionDatabase(t *testing.T) (*pgxpool.Pool, int64, string) {
	t.Helper()
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	id, rel := submissionRun(t, db)
	return db, id, rel
}

func submissionRun(t *testing.T, db *pgxpool.Pool) (int64, string) {
	t.Helper()
	var id int64
	rel := testpg.Release(t)
	if err := db.QueryRow(context.Background(), `INSERT INTO run(country,rel,state,snapshot) VALUES('vn',$1,'paused','{}') RETURNING id`, rel).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id, rel
}

func TestRebuild_DatabaseAbandonedReplacement(t *testing.T) {
	ctx := context.Background()
	db, id, rel := submissionDatabase(t)
	r, _, client, o := screenFixture(t)
	r.Repository = &PGRepository{Pool: db, Contract: classifyInvocation(t, db, false)}
	o.RunID, o.Release = id, rel
	o.Recipe, _ = NewRecipe("claude-sonnet-5-5", o.Recipe.TaxonomyHash)
	o.Documents = 124
	docs := make([]Document, 124)
	for i := range docs {
		docs[i] = Document{Key: fmt.Sprintf("vn:vbpl:%d", i+1), Title: "Synthetic legal title"}
	}
	client.input = replacementFixtureInput
	client.beforeCreate = nil
	abandonedID := seedUndispatchedScreen(t, r, o, docs).ID
	created := r.Now()
	r.Now = func() time.Time { return created.Add(25 * time.Hour) }
	if err := r.Reconcile(ctx, abandonedID, true); err != nil {
		t.Fatal(err)
	}
	client.ended = false
	if _, err := r.Screen(ctx, o, docs, families()); err == nil {
		t.Fatal("expected interrupted replacement polling")
	}
	if _, err := db.Exec(ctx, `DELETE FROM submission`); err != nil {
		t.Fatal(err)
	}
	if err := r.Rebuild(ctx); err != nil {
		t.Fatalf("rebuild abandoned attempt and replacement: %v", err)
	}
	var count int
	var state string
	var reserve int64
	var settled bool
	if err := db.QueryRow(ctx, `SELECT state,reserved_micro_usd,cost_settled FROM submission WHERE id=$1`, abandonedID).Scan(&state, &reserve, &settled); err != nil {
		t.Fatal(err)
	}
	if state != "abandoned" || reserve != 7499520 || settled {
		t.Fatalf("abandoned state %s reserve %d settled %t", state, reserve, settled)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("restored count %d error %v", count, err)
	}
	unlock, err := r.Repository.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := r.Repository.List(ctx)
	if err != nil {
		unlock()
		t.Fatal(err)
	}
	retained, err := r.verifyStore(rows, nil)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	original := retained.byID[abandonedID]
	finished, found, err := r.readCreatorRecord(original, ".creator.finished")
	if err != nil || !found || finished.Dispatched || retained.dispatched[abandonedID] || len(retained.attempts[abandonedID]) != 0 {
		t.Fatalf("original intent is not undispatched: finished=%+v found=%t err=%v", finished, found, err)
	}
	record := retained.abandonRecords[abandonedID]
	if record.Path == "" || !validKey(record.Hash) || !retained.retryAbandoned[abandonedID] {
		t.Fatal("abandonment has no verified listing proof")
	}
	listingDir := filepath.Join(r.IntentDir, filepath.FromSlash(record.Path))
	var start captureStart
	if err = readRetainedFile(filepath.Join(listingDir, "start.json"), &start); err != nil {
		t.Fatal(err)
	}
	if start.After == nil || start.Before == nil || start.CapturedAt == nil || !start.After.Equal(created.Add(-time.Minute)) || !start.Before.Equal(created.Add(25*time.Hour)) || !start.CapturedAt.Equal(created.Add(25*time.Hour)) {
		t.Fatalf("listing window %+v", start)
	}
	var end captureEnd
	if err = readRetainedFile(filepath.Join(listingDir, "end.json"), &end); err != nil || end.Records != 1 || end.Error != "" {
		t.Fatalf("listing end %+v error %v", end, err)
	}
	var raw string
	if err = readRetainedFile(filepath.Join(listingDir, captureRecordName(0)), &raw); err != nil {
		t.Fatal(err)
	}
	var page struct {
		Data []struct {
			ID     string `json:"id"`
			Status string `json:"processing_status"`
		} `json:"data"`
	}
	if err = json.Unmarshal([]byte(raw), &page); err != nil || len(page.Data) != 1 || page.Data[0].ID != "batch_synthetic" || page.Data[0].Status != "ended" {
		t.Fatalf("listing candidate %+v error %v", page, err)
	}
	resultDir := filepath.Join(r.IntentDir, "evidence", abandonedID, captureScope("batch_synthetic"))
	captures, err := os.ReadDir(resultDir)
	if err != nil || len(captures) != 1 {
		t.Fatalf("candidate captures %d error %v", len(captures), err)
	}
	if err = readRetainedFile(filepath.Join(resultDir, captures[0].Name(), "end.json"), &end); err != nil || end.Records != 0 || end.Error != "" {
		t.Fatalf("candidate results end %+v error %v", end, err)
	}
	cost, err := retained.ledgerCostFor("anthropic")
	if err != nil || cost != 7499520 {
		t.Fatalf("ledger total %d error %v", cost, err)
	}
	t.Run("budget releases evidenced abandonment", func(t *testing.T) {
		o.RunID, o.Release = submissionRun(t, db)
		o.Recipe, _ = NewRecipe("claude-haiku-5-5", o.Recipe.TaxonomyHash)
		o.Documents = 1
		o.Out = t.TempDir()
		client.input = 100
		before := client.creates
		if _, err := r.Screen(ctx, o, documents(), families()); err == nil || client.creates != before+1 {
			t.Fatalf("expected admission followed by interrupted polling: creates %d before %d error %v", client.creates, before, err)
		}
	})
}

func TestRebuild_DatabaseRejectsNewerRun(t *testing.T) {
	ctx := context.Background()
	db, id, rel := submissionDatabase(t)
	r, _, client, o := screenFixture(t)
	r.Repository = &PGRepository{Pool: db, Contract: classifyInvocation(t, db, false)}
	o.RunID, o.Release = id, rel
	s := Submission{ID: strings.Repeat("a", 32), RunID: id, Country: "vn", Release: rel, ScreenHash: strings.Repeat("a", 64), Recipe: o.Recipe, Items: []Item{{Key: "vn:vbpl:1", InputTokens: 100}}, State: "preparing", CreatedAt: r.Now(), Budget: "pilot", BudgetMicroUSD: 15000000, ReserveMicroUSD: 1029}
	s.Recipe.Provider = ""
	s.ItemsHash = itemsHash(s.Items)
	if err := r.writeIntent(s); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE run SET created_at=$1 WHERE id=$2`, s.CreatedAt.Add(time.Second), id); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("run %d is newer than intent %s", id, s.ID)
	if err := r.Rebuild(ctx); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("newer run: got %v, want %s", err, want)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial reconstruction left %d rows: %v", count, err)
	}
	client.beforeCreate = nil
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil || client.creates != 0 {
		t.Fatal("admission ignored incomplete reconstruction")
	}
	if _, err := db.Exec(ctx, `UPDATE run SET created_at=$1 WHERE id=$2`, s.CreatedAt.Add(-time.Second), id); err != nil {
		t.Fatal(err)
	}
	if err := r.Rebuild(ctx); err != nil {
		t.Fatalf("rebuild matching older run: %v", err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("restored %d rows: %v", count, err)
	}
}

func TestRebuild_DatabaseBusyRunLock(t *testing.T) {
	ctx := context.Background()
	db, id, rel := submissionDatabase(t)
	r, _, _, o := screenFixture(t)
	r.Repository = &PGRepository{Pool: db, Contract: classifyInvocation(t, db, false)}
	s := Submission{ID: strings.Repeat("a", 32), RunID: id, Country: "vn", Release: rel, ScreenHash: strings.Repeat("a", 64), Recipe: o.Recipe, Items: []Item{{Key: "vn:vbpl:1", InputTokens: 100}}, State: "preparing", CreatedAt: r.Now(), Budget: "pilot", BudgetMicroUSD: 15000000, ReserveMicroUSD: 1029}
	s.Recipe.Provider = ""
	s.ItemsHash = itemsHash(s.Items)
	if err := r.writeIntent(s); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM run WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	if err = r.Rebuild(ctx); err == nil || !strings.Contains(err.Error(), "run table busy; retry submission rebuild") {
		t.Fatalf("busy run lock: %v", err)
	}
	var count int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial reconstruction left %d rows: %v", count, err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = r.Rebuild(ctx); err != nil {
		t.Fatalf("rebuild after release: %v", err)
	}
}

func TestRebuild_DatabaseRejectsMismatchedCountry(t *testing.T) {
	ctx := context.Background()
	db, id, rel := submissionDatabase(t)
	r, _, client, o := screenFixture(t)
	r.Repository = &PGRepository{Pool: db, Contract: classifyInvocation(t, db, false)}
	o.RunID, o.Release = id, rel
	s := Submission{ID: strings.Repeat("a", 32), RunID: id, Country: "vn", Release: rel, ScreenHash: strings.Repeat("a", 64), Recipe: o.Recipe, Items: []Item{{Key: "vn:vbpl:1", InputTokens: 100}}, State: "preparing", CreatedAt: r.Now(), Budget: "pilot", BudgetMicroUSD: 15000000, ReserveMicroUSD: 1029}
	s.Recipe.Provider = ""
	s.ItemsHash = itemsHash(s.Items)
	if err := r.writeIntent(s); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE run SET country='xx' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("intent %s does not match run %d", s.ID, id)
	if err := r.Rebuild(ctx); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("country mismatch: got %v, want %s", err, want)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial reconstruction left %d rows: %v", count, err)
	}
	client.beforeCreate = nil
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil || client.creates != 0 {
		t.Fatal("admission ignored incomplete reconstruction")
	}
}

func TestRebuild_DatabaseRejectsMismatchedRun(t *testing.T) {
	ctx := context.Background()
	db, id, rel := submissionDatabase(t)
	var otherID int64
	if err := db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES('vn',$1,'paused','{}') RETURNING id`, testpg.ReleaseSuffixed(t)).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	r, _, client, o := screenFixture(t)
	r.Repository = &PGRepository{Pool: db, Contract: classifyInvocation(t, db, false)}
	o.RunID, o.Release = id, rel
	for i, runID := range []int64{id, otherID} {
		s := Submission{ID: strings.Repeat(string(rune('a'+i)), 32), RunID: runID, Country: "vn", Release: rel, ScreenHash: strings.Repeat(string(rune('a'+i)), 64), Recipe: o.Recipe, Items: []Item{{Key: "vn:vbpl:1", InputTokens: 100}}, State: "preparing", CreatedAt: r.Now(), Budget: "pilot", BudgetMicroUSD: 15000000, ReserveMicroUSD: 1029}
		s.Recipe.Provider = ""
		s.ItemsHash = itemsHash(s.Items)
		if err := r.writeIntent(s); err != nil {
			t.Fatal(err)
		}
	}
	want := fmt.Sprintf("intent %s does not match run %d", strings.Repeat("b", 32), otherID)
	if err := r.Rebuild(ctx); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("rebuild mismatch: got %v, want %s", err, want)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial reconstruction left %d rows: %v", count, err)
	}
	client.beforeCreate = nil
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil || client.creates != 0 {
		t.Fatal("admission ignored incomplete reconstruction")
	}
}

func TestRebuild_DatabaseAtomicAndBlocksIncompleteAdmission(t *testing.T) {
	ctx := context.Background()
	db, id, rel := submissionDatabase(t)
	r, _, client, o := screenFixture(t)
	r.Repository = &PGRepository{Pool: db, Contract: classifyInvocation(t, db, false)}
	o.RunID, o.Release = id, rel
	for i := 0; i < 2; i++ {
		s := Submission{ID: strings.Repeat(string(rune('a'+i)), 32), RunID: id, Country: "vn", Release: rel, ScreenHash: strings.Repeat(string(rune('a'+i)), 64), Recipe: o.Recipe, Items: []Item{{Key: "vn:vbpl:1", InputTokens: 100}}, State: "preparing", CreatedAt: r.Now(), Budget: "pilot", BudgetMicroUSD: 15000000, ReserveMicroUSD: 1029}
		if i == 1 {
			s.RunID = 9223372036854775807
		}
		s.Recipe.Provider = ""
		s.ItemsHash = itemsHash(s.Items)
		if err := r.writeIntent(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Rebuild(ctx); err == nil || !strings.Contains(err.Error(), "submission_run_id_fkey") {
		t.Fatalf("missing run rebuild: %v", err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial reconstruction left %d rows: %v", count, err)
	}
	client.beforeCreate = nil
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil || client.creates != 0 {
		t.Fatal("admission ignored incomplete reconstruction")
	}
}

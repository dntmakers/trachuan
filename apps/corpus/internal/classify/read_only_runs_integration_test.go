//go:build integration

package classify

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/jackc/pgx/v5/pgxpool"
)

type invocationClient struct {
	*fakeClient
	guard providerGuard
}

func (c invocationClient) CountTokens(ctx context.Context, p anthropic.MessageNewParams) (int64, error) {
	if err := c.guard.CheckProviderCall(ctx, true); err != nil {
		return 0, err
	}
	return c.fakeClient.CountTokens(ctx, p)
}

func (c invocationClient) Create(ctx context.Context, requests []batchapi.Request) (anthropic.MessageBatch, error) {
	if err := c.guard.CheckProviderCall(ctx, false); err != nil {
		return anthropic.MessageBatch{}, err
	}
	return c.fakeClient.Create(ctx, requests)
}

func invocationOf(t *testing.T, pool *pgxpool.Pool, mode batchapi.InvocationMode) *batchapi.Invocation {
	t.Helper()
	inv, err := batchapi.OpenInvocation(context.Background(), pool, batchapi.StoreRoots{OCR: t.TempDir(), Submissions: t.TempDir(), CheckPrivateFile: testPrivateFile}, mode)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := inv.Close(context.Background()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return inv
}

func lockFree(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var taken bool
	conn, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if err = conn.QueryRow(context.Background(), `SELECT pg_try_advisory_lock(-8039503068947233327)`).Scan(&taken); err != nil {
		t.Fatal(err)
	}
	if taken {
		if _, err = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(-8039503068947233327)`); err != nil {
			t.Fatal(err)
		}
	}
	return taken
}

func dryRunWrites(t *testing.T, pool *pgxpool.Pool, intentDir string) (int, bool) {
	t.Helper()
	var rows int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM submission`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(intentDir, "submissions"))
	return rows, err == nil && len(entries) > 0
}

func TestReadOnlyRuns_ScreenDryRunMatchesWriteMode(t *testing.T) {
	ctx := context.Background()
	db, runID, rel := submissionDatabase(t)
	var outputs []string
	for _, mode := range []batchapi.InvocationMode{batchapi.InvocationWrite, batchapi.InvocationReadOnly} {
		inv := invocationOf(t, db, mode)
		r, _, client, o := screenFixture(t)
		o.RunID, o.Release, o.DryRun = runID, rel, true
		r.Repository = &PGRepository{Pool: db, Contract: inv}
		r.Contract = inv
		r.Client = invocationClient{fakeClient: client, guard: inv}
		summary, err := r.Screen(ctx, o, documents(), families())
		if err != nil {
			t.Fatalf("mode %d dry run: %v", mode, err)
		}
		if mode == batchapi.InvocationReadOnly && !lockFree(t, db) {
			t.Fatal("a read-only dry run held the invocation lock")
		}
		if err = inv.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if rows, wrote := dryRunWrites(t, db, r.IntentDir); rows != 0 || wrote || client.creates != 0 || client.counts == 0 {
			t.Fatalf("mode %d dry run wrote rows %d files %v creates %d counts %d", mode, rows, wrote, client.creates, client.counts)
		}
		b, err := json.Marshal(summary)
		if err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, string(b))
	}
	if outputs[0] != outputs[1] {
		t.Fatalf("dry runs differ by mode:\n%s\n%s", outputs[0], outputs[1])
	}
}

func TestReadOnlyRuns_ArticlesDryRunMatchesWriteMode(t *testing.T) {
	ctx := context.Background()
	db, runID, rel := submissionDatabase(t)
	var outputs []string
	for _, mode := range []batchapi.InvocationMode{batchapi.InvocationWrite, batchapi.InvocationReadOnly} {
		inv := invocationOf(t, db, mode)
		r, _, client, o, families := runArticlesFixture(t)
		o.RunID, o.Release, o.DryRun = runID, rel, true
		r.Repository = &PGRepository{Pool: db, Contract: inv}
		r.Contract = inv
		r.Client = invocationClient{fakeClient: client, guard: inv}
		summary, err := r.Articles(ctx, o, "labels", articleInputs(1, ""), families, articleNodes())
		if err != nil {
			t.Fatalf("mode %d dry run: %v", mode, err)
		}
		if mode == batchapi.InvocationReadOnly && !lockFree(t, db) {
			t.Fatal("a read-only dry run held the invocation lock")
		}
		if err = inv.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if rows, wrote := dryRunWrites(t, db, r.IntentDir); rows != 0 || wrote || client.creates != 0 {
			t.Fatalf("mode %d dry run wrote rows %d files %v creates %d", mode, rows, wrote, client.creates)
		}
		b, err := json.Marshal(summary)
		if err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, string(b))
	}
	if outputs[0] != outputs[1] {
		t.Fatalf("dry runs differ by mode:\n%s\n%s", outputs[0], outputs[1])
	}
}

func TestReadOnlyRuns_AdmissionCannotWrite(t *testing.T) {
	ctx := context.Background()
	db, _, _ := submissionDatabase(t)
	repo := &PGRepository{Pool: db, Contract: invocationOf(t, db, batchapi.InvocationReadOnly)}
	unlock, err := repo.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	err = repo.Admission(ctx, func() error { return repo.Restore(ctx, nil) })
	if err == nil {
		t.Fatal("a read-only admission wrote")
	}
	if err = repo.Admission(ctx, func() error { _, listErr := repo.List(ctx); return listErr }); err != nil {
		t.Fatalf("a read-only admission could not read: %v", err)
	}
}

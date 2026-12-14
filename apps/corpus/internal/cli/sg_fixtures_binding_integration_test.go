//go:build integration

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/fixture"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSGFixtures_ResumePolicyBlocked(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private ACL verification is unavailable on this platform")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, sessionDir, private := filepath.Join(base, "sso-v1"), filepath.Join(base, "sso"), filepath.Join(base, "private")
	for _, p := range []string{root, sessionDir, private} {
		if err = os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = admission.Initialize(sessionDir); err != nil {
		t.Fatal(err)
	}
	if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
		t.Fatal(err)
	}
	store := ledger.New(pool)
	snapshot, err := store.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "manifest")
	binding, err := fixture.CreateCaptureBinding(root, path, "test", snapshot.Database, nil, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: at, MaxBytes: 40000000, MaxAttempts: 30, TotalBytes: 1200000000}
	if created, reserveErr := store.Reserve(ctx, r); reserveErr != nil || !created {
		t.Fatalf("reserve %v %v", created, reserveErr)
	}
	status := int32(302)
	if err = store.Finish(ctx, r.ID, ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeFailure, Paused: true}); err != nil {
		t.Fatal(err)
	}
	line := map[string]any{"fixture": 1, "url": fixture.Candidates()[0], "attempt": r.ID, "retry": 0, "route": r.Route, "started_at": at.Format(time.RFC3339), "elapsed_ms": 0, "sent": true, "status": 302, "headers": map[string]string{}, "waf_actions": []string{}, "pause_reasons": []string{"policy"}, "wire_bytes": 0, "expanded_bytes": 0, "overrun": false, "sha256": "", "size": 0, "redactions": map[string]int{"hidden_inputs": 0, "meta_tokens": 0, "nonces": 0, "scripts": 0}, "outcome": "redirect"}
	if err = json.NewEncoder(binding).Encode(line); err != nil {
		t.Fatal(err)
	}
	if err = binding.Sync(); err != nil {
		t.Fatal(err)
	}
	if err = binding.Close(); err != nil {
		t.Fatal(err)
	}
	old := runFixtureCapture
	calls := 0
	runFixtureCapture = func(context.Context, fixture.Config) (fixture.Result, error) { calls++; return fixture.Result{}, nil }
	t.Cleanup(func() { runFixtureCapture = old })
	if got := captureSession(ctx, sessionDir, store, nil, "test", root, path, "", true, true, nil, io.Discard); got != "capture failed" || calls != 0 {
		t.Fatalf("category %q calls %d", got, calls)
	}
}

func TestSGFixtures_BindingCleanup(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private ACL verification is unavailable on this platform")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, sessionDir, private := filepath.Join(base, "sso-v1"), filepath.Join(base, "sso"), filepath.Join(base, "private")
	for _, path := range []string{root, sessionDir, private} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = admission.Initialize(sessionDir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "manifest")
	binding := filepath.Join(root, "fixtures", "test", "binding.json")
	old := runFixtureCapture
	t.Cleanup(func() { runFixtureCapture = old })
	runFixtureCapture = func(_ context.Context, cfg fixture.Config) (fixture.Result, error) {
		for _, p := range []string{path, binding} {
			info, statErr := os.Stat(p)
			if statErr != nil || info.Mode().Perm() != 0600 {
				t.Errorf("file %s mode: %v %v", p, info, statErr)
			}
		}
		return fixture.Result{}, nil
	}
	for range 2 {
		if got := captureSession(ctx, sessionDir, ledger.New(pool), nil, "test", root, path, "", true, false, nil, io.Discard); got != "" {
			t.Fatalf("fresh category %q", got)
		}
		for _, p := range []string{path, binding} {
			if _, err = os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("empty evidence remains: %v", err)
			}
		}
	}
	runFixtureCapture = func(ctx context.Context, cfg fixture.Config) (fixture.Result, error) {
		_, reserveErr := cfg.Store.Reserve(ctx, ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: cfg.Session, Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), MaxBytes: 40000000, MaxAttempts: 30, TotalBytes: 1200000000})
		if reserveErr != nil {
			return fixture.Result{}, reserveErr
		}
		return fixture.Result{}, errors.New("injected stop")
	}
	if got := captureSession(ctx, sessionDir, ledger.New(pool), nil, "test", root, path, "", true, false, nil, io.Discard); got != "capture failed" {
		t.Fatalf("reserved category %q", got)
	}
	for _, p := range []string{path, binding} {
		if _, err = os.Stat(p); err != nil {
			t.Fatalf("reserved evidence missing: %v", err)
		}
	}
	runFixtureCapture = func(_ context.Context, cfg fixture.Config) (fixture.Result, error) {
		if cfg.Recorded[1].Attempts != 1 {
			t.Errorf("progress %+v", cfg.Recorded)
		}
		return fixture.Result{}, nil
	}
	if got := captureSession(ctx, sessionDir, ledger.New(pool), nil, "test", root, path, "", true, true, nil, io.Discard); got != "" {
		t.Fatalf("resume category %q", got)
	}
	for _, p := range []string{path, binding} {
		if _, err = os.Stat(p); err != nil {
			t.Fatalf("resumed evidence missing: %v", err)
		}
	}
	for _, kind := range []string{"manifest", "binding"} {
		t.Run("replacement-"+kind, func(t *testing.T) {
			id := "replace-" + kind
			manifestPath := filepath.Join(private, "manifest-"+kind)
			bindingPath := filepath.Join(root, "fixtures", id, "binding.json")
			target := manifestPath
			if kind == "binding" {
				target = bindingPath
			}
			runFixtureCapture = func(context.Context, fixture.Config) (fixture.Result, error) {
				if err := os.Rename(target, target+".original"); err != nil {
					return fixture.Result{}, err
				}
				if err := os.WriteFile(target, []byte("replacement"), 0600); err != nil {
					return fixture.Result{}, err
				}
				return fixture.Result{}, nil
			}
			if got := captureSession(ctx, sessionDir, ledger.New(pool), nil, id, root, manifestPath, "", true, false, nil, io.Discard); got != "manifest unavailable" {
				t.Fatalf("category %q", got)
			}
			data, err := os.ReadFile(target)
			if err != nil || string(data) != "replacement" {
				t.Fatalf("replacement lost: %q %v", data, err)
			}
			if _, err = os.Stat(target + ".original"); err != nil {
				t.Fatalf("original lost: %v", err)
			}
			other := manifestPath
			if kind == "manifest" {
				other = bindingPath
			}
			if _, err = os.Stat(other); err != nil {
				t.Fatalf("paired evidence lost: %v", err)
			}
		})
	}
}

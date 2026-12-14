//go:build integration

package fixture

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_CompletionResume(t *testing.T) {
	ctx, store, manifest := recoveryLedger(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	objects, err := sgcache.Open(root, "fixtures", "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, fetch, _, _, _, _ := configForTest()
	cfg.Store = store
	cfg.Objects = objects
	cfg.Manifest = manifest
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("valid"), WireBytes: 5, ExpandedBytes: 5}}
	if _, _, _, err = runAttempt(ctx, cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	progress, err := ReconcileCapture(context.Background(), manifest, "test", nil, snapshot, objects)
	if err != nil || !progress[11].Done || progress[11].Attempts != 1 {
		t.Fatalf("progress %+v error %v", progress, err)
	}
}

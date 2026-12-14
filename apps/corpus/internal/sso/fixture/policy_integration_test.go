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

func TestCapture_PolicyLedgerRoundTrip(t *testing.T) {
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
	cfg, fetch, _, gate, _, _ := configForTest()
	cfg.Store = store
	cfg.Objects = objects
	cfg.Manifest = manifest
	fetch.responses = []transport.Response{policyResponse(200, "text/html", "Singapore Statutes Online"), policyResponse(403, "text/plain", "")}
	result, err := Capture(ctx, cfg)
	if err != nil || result.Stopped != "recorded" || fetch.calls != 1 || gate.pauses == 0 {
		t.Fatalf("result %+v error %v calls %d pauses %d", result, err, fetch.calls, gate.pauses)
	}
	snapshot, err := store.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 1 || snapshot.Rows[0].Completion == nil || snapshot.Rows[0].Completion.Outcome != ledger.OutcomeSuccess || !snapshot.Rows[0].Completion.Paused {
		t.Fatalf("snapshot %+v", snapshot)
	}
	if _, err = ReconcileCapture(context.Background(), manifest, "test", nil, snapshot, objects); err != nil {
		t.Fatal(err)
	}
}

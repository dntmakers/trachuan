//go:build integration

package fixture

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type cancelRealFinishStore struct {
	*ledger.Ledger
	cancel context.CancelFunc
}

func (s cancelRealFinishStore) Finish(ctx context.Context, id string, c ledger.Completion) error {
	err := s.Ledger.Finish(ctx, id, c)
	s.cancel()
	return err
}

func TestCapture_CompleteRedirectResume(t *testing.T) {
	ctx, store, manifest := recoveryLedger(t)
	cfg, fetch, _, gate, _, _ := configForTest()
	skipToAct(&cfg)
	cfg.Store = store
	cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrPaused}
	cfg.Manifest = manifest
	received := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	fetch.responses = []transport.Response{{Sent: true, Status: 302, RetryAfter: []admission.RetryAfter{{Value: "60", ReceivedAt: received}}}, {Sent: true, Status: 200}}
	result, err := Capture(ctx, cfg)
	if err != nil || result.Stopped != "paused" || fetch.calls != 1 {
		t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
	}
	snapshot, err := store.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 1 || snapshot.Rows[0].Completion == nil || snapshot.Rows[0].Completion.Outcome != ledger.OutcomeFailure || !snapshot.Rows[0].Completion.Paused {
		t.Fatalf("snapshot %+v", snapshot)
	}
	progress, err := ReconcileCapture(ctx, manifest, "test", nil, snapshot, nil)
	if err != nil || !progress[11].Done {
		t.Fatalf("progress %+v error %v", progress, err)
	}
}

func TestCapture_CancelDuringFinishResume(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, store, manifest := recoveryLedger(t)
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
	skipToAct(&cfg)
	cfg.Store = cancelRealFinishStore{Ledger: store, cancel: cancel}
	cfg.Objects = objects
	cfg.Manifest = manifest
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("valid")}, {Sent: true, Status: 403}}
	result, err := Capture(ctx, cfg)
	if err != nil || result.Stopped != "cancelled" || fetch.calls != 1 {
		t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
	}
	snapshot, err := store.FixtureSnapshot(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 1 || snapshot.Rows[0].Completion == nil || snapshot.Rows[0].Completion.Outcome != ledger.OutcomeSuccess {
		t.Fatalf("snapshot %+v", snapshot)
	}
	progress, err := ReconcileCapture(context.Background(), manifest, "test", nil, snapshot, objects)
	if err != nil || !progress[11].Done {
		t.Fatalf("progress %+v error %v", progress, err)
	}
}

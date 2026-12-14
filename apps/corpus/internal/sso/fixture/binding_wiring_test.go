package fixture

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type bindingOrderStore struct {
	*fakeLedger
	beforeReserve func(ledger.Reservation) error
}

func (s bindingOrderStore) Reserve(ctx context.Context, r ledger.Reservation) (bool, error) {
	if err := s.beforeReserve(r); err != nil {
		return false, err
	}
	return s.fakeLedger.Reserve(ctx, r)
}

func TestCapture_UnexpectedDuplicateAfterSnapshot(t *testing.T) {
	requireBindingFilesystem(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0700); err != nil {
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
	db := strings.Repeat("a", 64)
	snapshot := ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}
	binding, err := CreateCaptureBinding(root, filepath.Join(base, "manifest"), "test", db, nil, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	cfg, fetch, store, gate, _, _ := configForTest()
	cfg.Resume = true
	cfg.Manifest = binding
	cfg.Objects = objects
	store.duplicate = true
	_, err = Capture(context.Background(), cfg)
	if !errors.Is(err, ErrManifestIncomplete) || fetch.calls != 0 || gate.pauses == 0 {
		t.Fatalf("error %v calls %d pauses %d", err, fetch.calls, gate.pauses)
	}
}

func TestCapture_ExtendsBindingBeforeExtraReservation(t *testing.T) {
	requireBindingFilesystem(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0700); err != nil {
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
	db := strings.Repeat("a", 64)
	snapshot := ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}
	binding, err := CreateCaptureBinding(root, filepath.Join(base, "manifest"), "test", db, nil, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	ref, err := objects.Put(context.Background(), []byte(`Singapore Statutes Online <a href="/Act/NEW">link</a>`))
	if err != nil {
		t.Fatal(err)
	}
	if err = writeManifest(binding, manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: "test-f11-r0", Route: ledger.RouteAct, StartedAt: "2026-01-01T00:00:00Z", Sent: true, Status: 200, Outcome: "recorded", SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{"content-type": "text/html"}, MediaType: "text/html", PauseReasons: []string{}}); err != nil {
		t.Fatal(err)
	}
	cfg, fetch, store, _, _, _ := configForTest()
	cfg.Resume = true
	cfg.Manifest = binding
	cfg.Objects = objects
	cfg.Extra = []string{"https://sso.agc.gov.sg/Act/NEW"}
	cfg.Recorded = make(map[int]Progress)
	for i := 1; i <= len(Candidates()); i++ {
		cfg.Recorded[i] = Progress{Done: true, Attempts: 1}
	}
	checked := false
	cfg.Store = bindingOrderStore{fakeLedger: store, beforeReserve: func(r ledger.Reservation) error {
		checked = true
		if r.ID != "test-f24-r0" || len(binding.BoundExtras()) != 1 || binding.BoundExtras()[0] != cfg.Extra[0] {
			t.Errorf("reservation or binding mismatch")
		}
		reopened, openErr := OpenCaptureBinding(root, filepath.Join(base, "manifest"), "test", db, cfg.Extra)
		if openErr != nil {
			return openErr
		}
		return reopened.Close()
	}}
	fetch.responses = []transport.Response{{Sent: true, Status: 403}}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Stopped != "denied" || !checked || fetch.calls != 1 {
		t.Fatalf("result %+v error %v checked %v calls %d", result, err, checked, fetch.calls)
	}
}

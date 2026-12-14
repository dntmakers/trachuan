package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/fixture"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

type fakeFixtureLedger struct{ calls, failAfter int }

func (s *fakeFixtureLedger) FixtureSnapshot(_ context.Context, id string) (ledger.FixtureSnapshot, error) {
	s.calls++
	if s.failAfter > 0 && s.calls > s.failAfter {
		return ledger.FixtureSnapshot{}, errors.New("snapshot unavailable")
	}
	return ledger.FixtureSnapshot{Scope: "fixture:" + id, Database: strings.Repeat("a", 64), ReadComplete: true}, nil
}
func (*fakeFixtureLedger) Reserve(context.Context, ledger.Reservation) (bool, error) {
	return false, errors.New("unexpected reserve")
}
func (*fakeFixtureLedger) Finish(context.Context, string, ledger.Completion) error {
	return errors.New("unexpected finish")
}

func TestSGFixtures_ManifestIncomplete(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	dir := filepath.Join(base, "sso")
	private := filepath.Join(base, "private")
	for _, path := range []string{root, dir, private} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = admission.Initialize(dir); err != nil {
		t.Fatal(err)
	}
	old := runFixtureCapture
	calls := 0
	runFixtureCapture = func(context.Context, fixture.Config) (fixture.Result, error) {
		calls++
		return fixture.Result{}, fixture.ErrManifestIncomplete
	}
	t.Cleanup(func() { runFixtureCapture = old })
	got := captureSession(context.Background(), dir, &fakeFixtureLedger{failAfter: 1}, nil, "test", root, filepath.Join(private, "manifest"), "", true, false, nil, io.Discard)
	if runtime.GOOS != "darwin" {
		if got != "manifest unavailable" || calls != 0 {
			t.Fatalf("unsupported platform category %q calls %d", got, calls)
		}
		for _, path := range []string{filepath.Join(private, "manifest"), filepath.Join(root, "fixtures", "test", "binding.json")} {
			if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("evidence created: %v", statErr)
			}
		}
		return
	}
	if got != "manifest_incomplete" || calls != 1 {
		t.Fatalf("category %q calls %d", got, calls)
	}
	if _, err := os.Stat(filepath.Join(private, "manifest")); err != nil {
		t.Fatalf("uncertain manifest removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "fixtures", "test", "binding.json")); err != nil {
		t.Fatalf("uncertain binding removed: %v", err)
	}
}

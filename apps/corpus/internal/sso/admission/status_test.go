package admission

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func snapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		files[entry.Name()] = data
	}
	return files
}

func assertSnapshot(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	after := snapshot(t, dir)
	if len(before) != len(after) {
		t.Fatalf("files changed: %v %v", before, after)
	}
	for name, data := range before {
		if !bytes.Equal(data, after[name]) {
			t.Fatalf("file changed: %s", name)
		}
	}
}

func TestInspect_CrashDecision(t *testing.T) {
	for _, locked := range []bool{false, true} {
		for _, open := range []bool{false, true} {
			for _, marker := range []bool{false, true} {
				want := locked && (open || marker)
				if got := crashedWithSnapshot(locked, open, marker); got != want {
					t.Errorf("locked=%v open=%v marker=%v got=%v want=%v", locked, open, marker, got, want)
				}
			}
		}
	}
}

func TestInspect_SnapshotHoldsSharedLock(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	value, err := readState(dir)
	if err != nil {
		t.Fatal(err)
	}
	value.Open = true
	if err = writeState(dir, value); err != nil {
		t.Fatal(err)
	}
	lock, held, err := acquireStatusLock(dir)
	if err != nil || !held {
		t.Fatalf("held=%v error=%v", held, err)
	}
	defer func() { _ = lock.Close() }()
	snap, marker, err := readStatusSnapshot(dir)
	if err != nil || !crashedWithSnapshot(held, snap.Open, marker) {
		t.Fatalf("state=%+v marker=%v error=%v", snap, marker, err)
	}
	if session, openErr := Open(dir, Config{RPS: 1, Concurrency: 1, Profile: "serial"}); openErr == nil {
		_ = session.Close()
		t.Fatal("session acquired exclusive lock during snapshot")
	}
}

func TestInspect_Initialized(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	status, err := Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if status.Paused || status.Crashed || status.HighWater.IsZero() || !status.RetryAfter.IsZero() || !status.NotBefore.IsZero() || status.RPS != 0 || status.Concurrency != 0 || status.Profile != "" {
		t.Fatalf("status %+v", status)
	}
	assertSnapshot(t, dir, before)
	s, err := Open(dir, Config{RPS: 1, Concurrency: 1, Profile: "serial"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInspect_LivePausedAndCrashed(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, dir, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		err := s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			return Outcome{Status: 403, RetryAfter: []RetryAfter{{Value: "120", ReceivedAt: time.Now()}}}, nil
		})
		if !errors.Is(err, ErrPaused) {
			t.Fatalf("denial %v", err)
		}
		before := snapshot(t, dir)
		live, err := Inspect(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !live.Paused || live.Crashed || !live.RetryAfter.Equal(s.state.RetryAfter) || !live.NotBefore.Equal(s.state.NotBefore) || !live.HighWater.Equal(s.state.HighWater) || live.RPS != 1 || live.Concurrency != 1 || live.Profile != "serial" {
			t.Fatalf("live status %+v", live)
		}
		if live.RetryAfter.IsZero() {
			t.Fatal("missing deadline")
		}
		assertSnapshot(t, dir, before)
		if closeErr := s.lock.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		before = snapshot(t, dir)
		crashed, err := Inspect(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !crashed.Paused || !crashed.Crashed || !crashed.RetryAfter.Equal(live.RetryAfter) {
			t.Fatalf("crashed status %+v", crashed)
		}
		assertSnapshot(t, dir, before)
	})
}

func TestInspect_StoredFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	value, err := readState(dir)
	if err != nil {
		t.Fatal(err)
	}
	value.Paused = true
	value.RetryAfter = value.HighWater.Add(time.Hour)
	value.NotBefore = value.HighWater.Add(2 * time.Hour)
	value.RPS, value.Concurrency, value.Profile = 7, 4, "reviewed"
	if writeErr := writeState(dir, value); writeErr != nil {
		t.Fatal(writeErr)
	}
	before := snapshot(t, dir)
	status, err := Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Paused || status.Crashed || !status.RetryAfter.Equal(value.RetryAfter) || !status.NotBefore.Equal(value.NotBefore) || !status.HighWater.Equal(value.HighWater) || status.RPS != 7 || status.Concurrency != 4 || status.Profile != "reviewed" {
		t.Fatalf("status %+v", status)
	}
	assertSnapshot(t, dir, before)
}

func TestInspect_CrashEvidence(t *testing.T) {
	for _, kind := range []string{"state", "marker"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := Initialize(dir); err != nil {
				t.Fatal(err)
			}
			if kind == "state" {
				value, err := readState(dir)
				if err != nil {
					t.Fatal(err)
				}
				value.Open = true
				if err := writeState(dir, value); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(filepath.Join(dir, "sso-open"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, dir)
			status, err := Inspect(dir)
			if err != nil || !status.Crashed {
				t.Fatalf("status %+v error %v", status, err)
			}
			assertSnapshot(t, dir, before)
		})
	}
}

func TestInspect_UnsafeLockAndMarker(t *testing.T) {
	for _, kind := range []string{"missing lock", "unsafe lock", "unsafe marker", "marker contents", "marker symlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := Initialize(dir); err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(dir, "sso.lock")
			marker := filepath.Join(dir, "sso-open")
			switch kind {
			case "missing lock":
				if err := os.Remove(lock); err != nil {
					t.Fatal(err)
				}
			case "unsafe lock":
				if err := os.Chmod(lock, 0644); err != nil {
					t.Fatal(err)
				}
			case "unsafe marker":
				if err := os.WriteFile(marker, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(marker, 0644); err != nil {
					t.Fatal(err)
				}
			case "marker contents":
				if err := os.WriteFile(marker, []byte("invalid"), 0600); err != nil {
					t.Fatal(err)
				}
			case "marker symlink":
				if err := os.Symlink(filepath.Join(dir, "sso-state.json"), marker); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, dir)
			if _, err := Inspect(dir); err == nil {
				t.Fatal("accepted unsafe lock or marker")
			}
			assertSnapshot(t, dir, before)
		})
	}
}

func TestInspect_ReleasesLockOnInvalidState(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sso-state.json")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Inspect(dir); err == nil {
		t.Fatal("accepted invalid state")
	}
	if err = os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, Config{RPS: 1, Concurrency: 1, Profile: "serial"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInspect_InvalidState(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt", "noncanonical", "oversized", "unsafe"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := Initialize(dir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "sso-state.json")
			switch kind {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "corrupt":
				if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "noncanonical":
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append([]byte(" "), data...), 0600); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 65537), 0600); err != nil {
					t.Fatal(err)
				}
			case "unsafe":
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, dir)
			if _, err := Inspect(dir); err == nil {
				t.Fatal("accepted invalid state")
			}
			assertSnapshot(t, dir, before)
		})
	}
}

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSSO_ErrorCategory(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{{admission.ErrPaused, "session paused"}, {admission.ErrWindowClosed, "outside the collection window"}, {admission.ErrClock, "clock check failed"}, {errors.New("secret-path"), "session unavailable"}} {
		got := admissionError(fmt.Errorf("private %w", tc.err))
		if got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}

func TestSGFixtures_OperatorErrors(t *testing.T) {
	if runtime.GOOS != "darwin" {
		return
	}
	t.Setenv("CORPUS_SSO_USER_AGENT", "test-automated-client")
	t.Setenv("CORPUS_DATABASE_URL", "://invalid")
	for _, tc := range []struct {
		name, want                                                                string
		permission, initialize, paused, unsafeManifest, missingStore, badDatabase bool
	}{
		{"missing permission", "permission record unavailable", false, true, false, false, false, false},
		{"stale permission", "permission record unavailable", true, false, false, false, false, false},
		{"future permission", "permission record unavailable", true, false, false, false, false, false},
		{"wrong source", "permission record unavailable", true, false, false, false, false, false},
		{"wrong hash", "permission record unavailable", true, false, false, false, false, false},
		{"wrong use", "permission record unavailable", true, false, false, false, false, false},
		{"uninitialized session", "session unavailable", true, false, false, false, false, false},
		{"paused session", "session paused", true, true, true, false, false, false},
		{"held lock", "session unavailable", true, true, false, false, false, false},
		{"crashed session", "session unavailable", true, true, false, false, false, false},
		{"unsafe manifest", "manifest unavailable", true, true, false, true, false, false},
		{"missing store", "store unavailable", true, true, false, false, true, false},
		{"invalid database", "database unavailable", true, true, false, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			private := filepath.Join(base, "private")
			if err = os.Mkdir(private, 0700); err != nil {
				t.Fatal(err)
			}
			locks := filepath.Join(base, "sso")
			if err = os.Mkdir(locks, 0700); err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(base, "sso-v1")
			if !tc.missingStore {
				if err = os.Mkdir(root, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.badDatabase {
				t.Setenv("CORPUS_DATABASE_URL", "://invalid")
			}
			permission := filepath.Join(private, "permission.json")
			if tc.permission {
				date := time.Now().In(time.FixedZone("Singapore", 8*60*60)).Format("2006-01-02")
				if tc.name == "stale permission" {
					date = "2000-01-01"
				}
				if tc.name == "future permission" {
					date = "2999-01-01"
				}
				source, hash, use := "https://sso.agc.gov.sg/Terms-of-Use", strings.Repeat("a", 64), "fixtures"
				switch tc.name {
				case "wrong source":
					source = "invalid"
				case "wrong hash":
					hash = "invalid"
				case "wrong use":
					use = "other"
				}
				body := `{"source":"` + source + `","reviewed":"` + date + `","terms_sha256":"` + hash + `","uses":["` + use + `"]}`
				if err = os.WriteFile(permission, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.initialize {
				if err = admission.Initialize(locks); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "crashed session" {
				if err = os.WriteFile(filepath.Join(locks, "sso-open"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.paused {
				session, e := admission.Open(locks, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"})
				if e != nil {
					t.Fatal(e)
				}
				if e = session.Pause(); e != nil {
					t.Fatal(e)
				}
				if e = session.Close(); e != nil {
					t.Fatal(e)
				}
			}
			if tc.name == "held lock" {
				session, e := admission.Open(locks, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"})
				if e != nil {
					t.Fatal(e)
				}
				t.Cleanup(func() {
					if closeErr := session.Close(); closeErr != nil {
						t.Error(closeErr)
					}
				})
			}
			manifestDir := private
			if tc.unsafeManifest {
				manifestDir = filepath.Join(base, "public")
				if err = os.Mkdir(manifestDir, 0755); err != nil {
					t.Fatal(err)
				}
				if err = os.Chmod(manifestDir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			dirCalls := 0
			oldConnect := connectFixtureDB
			connectFixtureDB = func(context.Context, string) (*pgxpool.Pool, error) {
				if tc.badDatabase {
					return nil, errors.New("database failure")
				}
				return nil, nil
			}
			t.Cleanup(func() { connectFixtureDB = oldConnect })
			old := ssoDir
			ssoDir = func() (string, error) { dirCalls++; return locks, nil }
			t.Cleanup(func() { ssoDir = old })
			var out, errout bytes.Buffer
			args := []string{"sg-fixtures", "capture", "--id", "test", "--store", root, "--manifest", filepath.Join(manifestDir, "manifest"), "--permission", permission, "--clock-synced"}
			code := 1
			if tc.name == "held lock" || tc.unsafeManifest || tc.missingStore {
				category := captureSession(context.Background(), locks, &fakeFixtureLedger{}, nil, "test", root, filepath.Join(manifestDir, "manifest"), permission, true, false, nil, &out)
				_, _ = fmt.Fprintln(&errout, category)
			} else {
				code = Run(context.Background(), args, &out, &errout)
			}
			if code != 1 || strings.TrimSpace(errout.String()) != tc.want {
				t.Fatalf("code %d output %q want %q", code, errout.String(), tc.want)
			}
			if tc.missingStore {
				if _, statErr := os.Stat(filepath.Join(manifestDir, "manifest")); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("manifest created before store: %v", statErr)
				}
			}
			if tc.want == "permission record unavailable" && dirCalls != 1 {
				t.Fatal("legacy preflight did not resolve the session directory")
			}
			if tc.name == "paused session" {
				for _, path := range []string{filepath.Join(root, "fixtures"), filepath.Join(manifestDir, "manifest")} {
					if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
						t.Fatalf("paused session created evidence: %v", statErr)
					}
				}
			}
			if tc.name == "missing permission" {
				if _, statErr := os.Stat(filepath.Join(locks, "sso-open")); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("session opened before permission check: %v", statErr)
				}
			}
			if strings.Contains(errout.String(), base) || strings.Contains(errout.String(), "unused") {
				t.Fatal("private value in error")
			}
		})
	}
}

func TestSSO_UnavailableCategory(t *testing.T) {
	old := ssoDir
	ssoDir = func() (string, error) { return filepath.Join(t.TempDir(), "missing"), nil }
	t.Cleanup(func() { ssoDir = old })
	var out, errout bytes.Buffer
	if code := Run(context.Background(), []string{"sso", "status"}, &out, &errout); code != 1 || strings.TrimSpace(errout.String()) != "session unavailable" {
		t.Fatalf("code %d error %q", code, errout.String())
	}
}

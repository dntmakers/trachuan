package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSSO_PrivateDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	locks := filepath.Join(home, ".cache", "trachuan", "locks")
	if err := os.MkdirAll(locks, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locks, 0755); err != nil {
		t.Fatal(err)
	}
	job := filepath.Join(locks, "heavy-job.lock")
	if err := os.WriteFile(job, []byte("job"), 0644); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if code := Run(context.Background(), []string{"sso", "init"}, &out, &errout); code != 0 {
		t.Fatalf("init %d: %s", code, errout.String())
	}
	stateDir := filepath.Join(home, ".cache", "trachuan", "sso")
	info, err := os.Lstat(stateDir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatalf("state directory %v %v", info, err)
	}
	info, err = os.Stat(locks)
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("job directory changed: %v %v", info, err)
	}
	data, err := os.ReadFile(job)
	if err != nil || string(data) != "job" {
		t.Fatalf("job lock changed: %q %v", data, err)
	}
	for _, mode := range []os.FileMode{0755, 0700 | os.ModeSticky} {
		if err := os.Chmod(stateDir, mode); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errout.Reset()
		if code := Run(context.Background(), []string{"sso", "status"}, &out, &errout); code == 0 || out.Len() != 0 {
			t.Fatalf("unsafe directory mode %v accepted: %d %s", mode, code, out.String())
		}
	}
}

func TestSSO_LegacyState(t *testing.T) {
	for _, entry := range []string{"sso.lock", "sso-state.json", "sso-open", "broken-link", "ambiguous-directory"} {
		t.Run(entry, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			parent := filepath.Join(home, ".cache", "trachuan")
			dir := filepath.Join(parent, "sso")
			legacy := filepath.Join(parent, "locks")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := admission.Initialize(dir); err != nil {
				t.Fatal(err)
			}
			session, err := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"})
			if err != nil {
				t.Fatal(err)
			}
			if err = session.Pause(); err != nil {
				t.Fatal(err)
			}
			if err = session.Close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(dir, "sso-state.json"))
			if err != nil {
				t.Fatal(err)
			}
			if entry == "ambiguous-directory" {
				if err = os.Symlink(filepath.Join(home, "missing"), legacy); err != nil {
					t.Fatal(err)
				}
			} else {
				if err = os.MkdirAll(legacy, 0755); err != nil {
					t.Fatal(err)
				}
				if entry == "broken-link" {
					if err = os.Symlink(filepath.Join(home, "missing"), filepath.Join(legacy, "sso.lock")); err != nil {
						t.Fatal(err)
					}
				} else if err = os.WriteFile(filepath.Join(legacy, entry), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("CORPUS_SSO_USER_AGENT", "test-automated-client")
			t.Setenv("CORPUS_DATABASE_URL", "://invalid")
			capture := []string{"sg-fixtures", "capture", "--id", "test", "--store", filepath.Join(home, "store"), "--manifest", filepath.Join(home, "manifest"), "--permission", filepath.Join(home, "missing-permission"), "--clock-synced"}
			permission := filepath.Join(home, "permission")
			date := time.Now().In(time.FixedZone("Singapore", 8*60*60)).Format("2006-01-02")
			body := `{"source":"https://sso.agc.gov.sg/Terms-of-Use","reviewed":"` + date + `","terms_sha256":"` + strings.Repeat("a", 64) + `","uses":["fixtures"]}`
			if err = os.WriteFile(permission, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			validCapture := append([]string{}, capture...)
			validCapture[len(validCapture)-2] = permission
			oldConnect := connectFixtureDB
			connectFixtureDB = func(context.Context, string) (*pgxpool.Pool, error) {
				t.Fatal("legacy capture attempted a database connection")
				return nil, nil
			}
			t.Cleanup(func() { connectFixtureDB = oldConnect })
			for _, args := range [][]string{{"sso", "init"}, {"sso", "status"}, {"sso", "resume", "--reconciled"}, {"sso"}, {"sg-fixtures", "capture"}, capture, validCapture, append(append([]string{}, capture...), "--resume")} {
				var out, errout bytes.Buffer
				if code := Run(context.Background(), args, &out, &errout); code != 1 || out.Len() != 0 || !strings.Contains(errout.String(), "legacy state") {
					t.Errorf("%v: code %d output %q error %q", args, code, out.String(), errout.String())
				}
			}
			if s, openErr := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"}); openErr == nil {
				_ = s.Close()
				t.Error("admission opened with legacy state")
			}
			for _, name := range []string{"store", "manifest"} {
				if _, statErr := os.Lstat(filepath.Join(home, name)); !os.IsNotExist(statErr) {
					t.Fatalf("capture created %s: %v", name, statErr)
				}
			}
			after, err := os.ReadFile(filepath.Join(dir, "sso-state.json"))
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("paused state changed", err)
			}
		})
	}
}

package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/fixture"
)

func TestSGFixtures_ManifestLifecycle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		return
	}
	t.Setenv("CORPUS_SSO_USER_AGENT", "test-automated-client")
	t.Setenv("CORPUS_DATABASE_URL", "://invalid")
	for _, tc := range []struct {
		name               string
		resume, line, keep bool
	}{{"empty new", false, false, false}, {"one line", false, true, true}, {"empty resume", true, false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			private := filepath.Join(base, "private")
			root := filepath.Join(base, "sso-v1")
			locks := filepath.Join(base, "sso")
			for _, p := range []string{private, root, locks} {
				if err = os.Mkdir(p, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err = admission.Initialize(locks); err != nil {
				t.Fatal(err)
			}
			date := time.Now().In(time.FixedZone("Singapore", 8*60*60)).Format("2006-01-02")
			permission := filepath.Join(private, "permission")
			body := `{"source":"https://sso.agc.gov.sg/Terms-of-Use","reviewed":"` + date + `","terms_sha256":"` + strings.Repeat("a", 64) + `","uses":["fixtures"]}`
			if err = os.WriteFile(permission, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			manifest := filepath.Join(private, "manifest")
			store := &fakeFixtureLedger{}
			if tc.resume {
				if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
					t.Fatal(err)
				}
				snapshot, snapErr := store.FixtureSnapshot(context.Background(), "test")
				if snapErr != nil {
					t.Fatal(snapErr)
				}
				binding, bindErr := fixture.CreateCaptureBinding(root, manifest, "test", snapshot.Database, nil, snapshot)
				if bindErr != nil {
					t.Fatal(bindErr)
				}
				if closeErr := binding.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
			}
			oldCapture := runFixtureCapture
			runFixtureCapture = func(_ context.Context, cfg fixture.Config) (fixture.Result, error) {
				if tc.line {
					if _, e := io.WriteString(cfg.Manifest, "line\n"); e != nil {
						return fixture.Result{}, e
					}
				}
				return fixture.Result{Stopped: "permission"}, nil
			}
			t.Cleanup(func() { runFixtureCapture = oldCapture })
			if category := captureSession(context.Background(), locks, store, nil, "test", root, manifest, permission, true, tc.resume, nil, io.Discard); category != "permission record unavailable" {
				t.Fatalf("category %q", category)
			}
			_, err = os.Stat(manifest)
			if (err == nil) != tc.keep {
				t.Fatalf("manifest keep %v err %v", tc.keep, err)
			}
		})
	}
}

func TestSGFixtures_SkippedResult(t *testing.T) {
	var out bytes.Buffer
	category := writeFixtureResult(&out, fixture.Result{Recorded: 2, Attempts: 3, Skipped: 1})
	if category != "capture failed" || !bytes.Contains(out.Bytes(), []byte(`"skipped":1`)) {
		t.Fatalf("category %q result %s", category, out.String())
	}
	out.Reset()
	category = writeFixtureResult(&out, fixture.Result{})
	if category != "" || !bytes.Contains(out.Bytes(), []byte(`"skipped":0`)) {
		t.Fatalf("category %q result %s", category, out.String())
	}
}

func TestSGFixtures_RelativePaths(t *testing.T) {
	t.Setenv("CORPUS_SSO_USER_AGENT", "test-automated-client")
	t.Setenv("CORPUS_DATABASE_URL", "://invalid")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ store, manifest, permission string }{{"relative", filepath.Join(dir, "m"), filepath.Join(dir, "p")}, {filepath.Join(dir, "sso-v1"), "relative", filepath.Join(dir, "p")}, {filepath.Join(dir, "sso-v1"), filepath.Join(dir, "m"), "relative"}} {
		var out, errout bytes.Buffer
		args := []string{"sg-fixtures", "capture", "--id", "test", "--store", test.store, "--manifest", test.manifest, "--permission", test.permission, "--clock-synced"}
		if code := Run(context.Background(), args, &out, &errout); code != 2 {
			t.Fatalf("args %v code %d", args, code)
		}
	}
}
func TestSGFixtures_ResumeMissingManifestDuringCapture(t *testing.T) {
	if runtime.GOOS != "darwin" {
		return
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(base, "private")
	root := filepath.Join(base, "sso-v1")
	for _, p := range []string{private, root} {
		if err = os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	locks := filepath.Join(base, "sso")
	if err = os.Mkdir(locks, 0700); err != nil {
		t.Fatal(err)
	}
	if err = admission.Initialize(locks); err != nil {
		t.Fatal(err)
	}
	category := captureSession(context.Background(), locks, &fakeFixtureLedger{}, nil, "test", root, filepath.Join(private, "missing"), "", true, true, nil, io.Discard)
	if category != "manifest_incomplete" {
		t.Fatalf("category %q", category)
	}
	if _, err = os.Stat(filepath.Join(private, "missing")); !os.IsNotExist(err) {
		t.Fatalf("resume manifest created: %v", err)
	}
}

func TestSGFixtures_ResumeMissingManifest(t *testing.T) {
	if runtime.GOOS != "darwin" {
		return
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(dir, "private")
	if err = os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "missing")
	f, err := openFixtureManifest(path, true)
	if err == nil {
		_ = f.Close()
		t.Fatal("created a resume manifest")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("manifest exists: %v", err)
	}
}

func TestSGFixtures_ManifestPrivate(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "private")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "manifest")
	f, err := openFixtureManifest(path, false)
	if runtime.GOOS != "darwin" {
		if err == nil {
			_ = f.Close()
			t.Fatal("accepted unsupported ACL inspection")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = openFixtureManifest(path, false); err == nil {
		t.Fatal("replaced manifest")
	}
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = openFixtureManifest(path, true); err == nil {
		t.Fatal("accepted public manifest")
	}
}

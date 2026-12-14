package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
)

func TestSSO_InitStatus(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := ssoDir
	ssoDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { ssoDir = old })
	var out, errout bytes.Buffer
	if code := Run(context.Background(), []string{"sso", "init"}, &out, &errout); code != 0 {
		t.Fatalf("init %d %s", code, errout.String())
	}
	out.Reset()
	errout.Reset()
	if code := Run(context.Background(), []string{"sso", "status"}, &out, &errout); code != 0 {
		t.Fatalf("status %d %s", code, errout.String())
	}
	var v map[string]any
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
}
func TestSSO_ResumePaused(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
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
	old := ssoDir
	ssoDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { ssoDir = old })
	var out, errout bytes.Buffer
	if code := Run(context.Background(), []string{"sso", "resume", "--reconciled"}, &out, &errout); code != 0 {
		t.Fatalf("exit %d error %s", code, errout.String())
	}
	status, err := admission.Inspect(dir)
	if err != nil || status.Paused {
		t.Fatalf("status %+v error %v", status, err)
	}
}

func TestSSO_Usage(t *testing.T) {
	for _, args := range [][]string{{"sso"}, {"sso", "resume"}, {"sso", "unknown"}, {"sso", "init", "extra"}} {
		var out, errout bytes.Buffer
		if code := Run(context.Background(), args, &out, &errout); code != 2 {
			t.Errorf("%v exit %d", args, code)
		}
	}
}
func TestSGFixtures_Usage(t *testing.T) {
	for _, key := range []string{"CORPUS_DATABASE_URL", "CORPUS_SSO_USER_AGENT"} {
		t.Setenv(key, "")
	}
	cases := [][]string{{"sg-fixtures"}, {"sg-fixtures", "capture"}, {"sg-fixtures", "capture", "--id", "test", "--store", "relative", "--manifest", filepath.Join(t.TempDir(), "manifest"), "--permission", filepath.Join(t.TempDir(), "permission"), "--clock-synced"}}
	for _, args := range cases {
		var out, errout bytes.Buffer
		if code := Run(context.Background(), args, &out, &errout); code != 2 {
			t.Errorf("%v exit %d %s", args, code, errout.String())
		}
	}
}

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/testwait"
)

func TestBatchContractCommand_WiresTheRealVerifierBuildAndHome(t *testing.T) {
	deps := productionBatchContract()
	if reflect.ValueOf(deps.verify).Pointer() != reflect.ValueOf(releaseverify.VerifyWorkshopAuthorization).Pointer() {
		t.Fatal("the command does not verify with releaseverify.VerifyWorkshopAuthorization")
	}
	if reflect.ValueOf(deps.buildInfo).Pointer() != reflect.ValueOf(debug.ReadBuildInfo).Pointer() {
		t.Fatal("the command does not read its own build information")
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	home, err := deps.home()
	if err != nil || home != filepath.Clean(account.HomeDir) {
		t.Fatalf("home %q, want the account home %q: %v", home, account.HomeDir, err)
	}
}

func TestBatchContractCommand_UsageAndUnreadableAuthorization(t *testing.T) {
	called := false
	deps := batchContractDependencies{
		verify: func(context.Context, []byte, []byte, []byte) (*releaseverify.WorkshopAuthorization, error) {
			called = true
			return nil, errors.New("unexpected verification")
		},
		home:      func() (string, error) { return t.TempDir(), nil },
		buildInfo: func() (*debug.BuildInfo, bool) { return nil, false },
	}
	ctx := testwait.Context(t, context.Background())
	for _, args := range [][]string{nil, {"record"}, {"record", "--authorization"}, {"verify", "--authorization", "dir"}, {"record", "--authorization", "a", "--authorization", "b"}, {"record", "--authorization", "dir", "--dry-run"}, {"record", "--authorization", ""}} {
		var out, errout bytes.Buffer
		if code := deps.run(ctx, args, &out, &errout); code != 2 || out.Len() != 0 || errout.String() != "usage: corpus batch-contract record --authorization <dir>\n" {
			t.Fatalf("%q: exit %d %q %q", args, code, out.String(), errout.String())
		}
	}
	base := t.TempDir()
	for _, name := range []string{"ocr", "submissions", "checkpoints", "artifacts"} {
		if err := os.Mkdir(filepath.Join(base, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CORPUS_DATABASE_URL", "postgres://127.0.0.1:1/unreachable")
	t.Setenv("CORPUS_OCR_STORE", filepath.Join(base, "ocr"))
	t.Setenv("CORPUS_SUBMISSIONS_DIR", filepath.Join(base, "submissions"))
	t.Setenv("CORPUS_CHECKPOINT_DIR", filepath.Join(base, "checkpoints"))
	t.Setenv("CORPUS_ARTIFACTS", filepath.Join(base, "artifacts"))
	var out, errout bytes.Buffer
	code := deps.run(ctx, []string{"record", "--authorization", filepath.Join(base, "absent")}, &out, &errout)
	if code != 1 || out.Len() != 0 || !strings.HasPrefix(errout.String(), "batch response authorization_unverified: ") || strings.Count(errout.String(), "\n") != 1 || strings.Contains(errout.String(), base) || called {
		t.Fatalf("exit %d %q %q", code, out.String(), errout.String())
	}
	var usage bytes.Buffer
	if Run(ctx, []string{"batch-contract"}, &out, &usage) != 2 || !strings.Contains(usage.String(), "batch-contract record") {
		t.Fatalf("corpus does not dispatch batch-contract: %q", usage.String())
	}
}

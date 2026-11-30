package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func activationFixture(t *testing.T) openAIActivation {
	t.Helper()
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	return openAIActivation{1, recipe, "openai-frameworks-standard", hashLine([]byte(`{"organization_id":"org","project_id":"project"}`)), 10, hashLine([]byte("request")), 100, 20, 100, 110}
}

func TestOpenAIActivation_Validation(t *testing.T) {
	base := activationFixture(t)
	cases := []struct {
		name   string
		change func(*openAIActivation)
		valid  bool
	}{
		{"valid", func(a *openAIActivation) {}, true},
		{"schema", func(a *openAIActivation) { a.SchemaVersion = 2 }, false},
		{"recipe", func(a *openAIActivation) { a.RecipeSHA256 = "bad" }, false},
		{"profile", func(a *openAIActivation) { a.AccountProfile = "bad" }, false},
		{"identity", func(a *openAIActivation) { a.IdentitySHA256 = "bad" }, false},
		{"page count zero", func(a *openAIActivation) { a.PageCount = 0 }, false},
		{"page count excess", func(a *openAIActivation) { a.PageCount = maxPages + 1 }, false},
		{"request digest", func(a *openAIActivation) { a.FramingRequestSHA256 = "bad" }, false},
		{"framing", func(a *openAIActivation) { a.FramingInputTokens = 0 }, false},
		{"bytes", func(a *openAIActivation) { a.TextAddedBytes = 0 }, false},
		{"baseline", func(a *openAIActivation) { a.TextBaselineInputTokens = 0 }, false},
		{"sample", func(a *openAIActivation) { a.TextSampleInputTokens = 0 }, false},
		{"zero delta", func(a *openAIActivation) { a.TextSampleInputTokens = a.TextBaselineInputTokens }, false},
		{"below ratio", func(a *openAIActivation) { a.TextAddedBytes = 19 }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := base
			tc.change(&a)
			_, _, err := encodeOpenAIActivation(a)
			if (err == nil) != tc.valid {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestOpenAIActivation_RejectsPublicWorkRoot(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, "ocr"), 0700); err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	digest, err := writeOpenAIActivation(root, a)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = readOpenAIActivation(root, digest); err == nil {
		t.Error("read from public work root")
	}
	a.FramingInputTokens++
	if _, err = writeOpenAIActivation(root, a); err == nil {
		t.Error("wrote to public work root")
	}
}

func TestOpenAIActivation_PrivateRoundTrip(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, "ocr"), 0700); err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	digest, err := writeOpenAIActivation(root, a)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readOpenAIActivation(root, digest)
	if err != nil || got != a {
		t.Fatalf("got %+v %v", got, err)
	}
	if again, writeErr := writeOpenAIActivation(root, a); writeErr != nil || again != digest {
		t.Fatalf("repeat write: digest=%s error=%v", again, writeErr)
	}
	if _, err = readOpenAIActivation(root, strings.Repeat("a", 64)); err == nil {
		t.Fatal("accepted missing digest")
	}
	path := filepath.Join(root, "ocr", "activation", digest+".json")
	data, _, err := encodeOpenAIActivation(a)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema_version":1,"recipe_sha256":"` + a.RecipeSHA256 + `","account_profile":"openai-frameworks-standard","identity_sha256":"` + a.IdentitySHA256 + `","page_count":10,"framing_request_sha256":"` + a.FramingRequestSHA256 + `","framing_input_tokens":100,"text_added_bytes":20,"text_baseline_input_tokens":100,"text_sample_input_tokens":110}`
	if string(data) != want {
		t.Fatalf("unexpected canonical record %s", data)
	}
	wrongDigest := strings.Repeat("a", 64)
	if err = os.WriteFile(filepath.Join(root, "ocr", "activation", wrongDigest+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readOpenAIActivation(root, wrongDigest); err == nil {
		t.Fatal("accepted valid record at wrong hash")
	}
	if err = os.WriteFile(path, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = writeOpenAIActivation(root, a); err == nil {
		t.Fatal("accepted differing record")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(root, "ocr", "activation", wrongDigest+".json"), path); err != nil {
		t.Fatal(err)
	}
	if _, err = readOpenAIActivation(root, digest); err == nil {
		t.Fatal("accepted symlink")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	noncanonicalDigest := hashLine(data)
	if err = os.WriteFile(filepath.Join(root, "ocr", "activation", noncanonicalDigest+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readOpenAIActivation(root, noncanonicalDigest); err == nil {
		t.Fatal("accepted noncanonical JSON")
	}
	if err = os.WriteFile(path, []byte(strings.Repeat("x", 1024*1024+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readOpenAIActivation(root, digest); err == nil || err.Error() != "invalid OCR state" {
		t.Fatalf("expected read limit error, got %v", err)
	}
}

func TestOpenAIActivation_UnreadableDirectoryFailsCapture(t *testing.T) {
	l, _, _ := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	path := filepath.Join(l.work, "ocr", "activation")
	if err := os.Mkdir(path, 0000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(path, 0700) }()
	_, err := readOpenAIActivation(l.work, strings.Repeat("a", 64))
	if !errors.Is(err, releaseverify.ErrPrivateIO) {
		t.Fatalf("I/O error lost: %v", err)
	}
	if err = captureProofError(l, err); !errors.Is(err, releaseverify.ErrPrivateIO) {
		t.Fatalf("capture accepted unreadable activation directory: %v", err)
	}
}

func TestOpenAIActivation_UnreadableHomeFailsCapture(t *testing.T) {
	l, _, _ := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	home := t.TempDir()
	if err := os.Chmod(home, 0000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(home, 0700) }()
	t.Setenv("HOME", home)
	_, err := readOpenAIActivation(l.work, strings.Repeat("a", 64))
	if !errors.Is(err, releaseverify.ErrPrivateIO) {
		t.Fatalf("home I/O error lost: %v", err)
	}
	if err = captureProofError(l, err); !errors.Is(err, releaseverify.ErrPrivateIO) {
		t.Fatalf("capture accepted unreadable home: %v", err)
	}
}

func TestLedger_UnreadableHomeRejectsInitAndOpen(t *testing.T) {
	l, _, now := cancellationFixture(t)
	work := l.work
	managed := filepath.Join(filepath.Dir(work), "managed")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.Chmod(home, 0000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(home, 0700) }()
	t.Setenv("HOME", home)
	if err := validateInitState(managed, work); !errors.Is(err, releaseverify.ErrPrivateIO) {
		t.Fatalf("init accepted unreadable home: %v", err)
	}
	opened, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return now })
	if err == nil {
		_ = opened.Close()
		t.Fatal("open accepted unreadable home")
	}
}

func TestOpenAIActivation_UnsafeDirectoryFailsCapture(t *testing.T) {
	l, _, _ := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	if err := os.Symlink(t.TempDir(), filepath.Join(l.work, "ocr", "activation")); err != nil {
		t.Fatal(err)
	}
	_, err := readOpenAIActivation(l.work, strings.Repeat("a", 64))
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("unsafe path error lost: %v", err)
	}
	if err = captureProofError(l, err); !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("capture accepted unsafe activation directory: %v", err)
	}
}

func TestOpenAIActivation_LedgerAcceptsActivationDirectory(t *testing.T) {
	l, _, _ := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	if _, err := writeOpenAIActivation(l.work, activationFixture(t)); err != nil {
		t.Fatal(err)
	}
	if err := inspectOCRRoot(l.work); err != nil {
		t.Fatalf("activation prevents ledger use: %v", err)
	}
}

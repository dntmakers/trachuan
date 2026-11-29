package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func activationFixture(t *testing.T) openAIActivation {
	t.Helper()
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	return openAIActivation{1, recipe, "openai-frameworks-standard", 10, hashLine([]byte("request")), 100, 20, 100, 110}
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

func TestOpenAIActivation_PrivateRoundTrip(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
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
	if _, err = writeOpenAIActivation(root, a); err == nil {
		t.Fatal("replaced existing record")
	}
	if _, err = readOpenAIActivation(root, strings.Repeat("a", 64)); err == nil {
		t.Fatal("accepted missing digest")
	}
	path := filepath.Join(root, "ocr", "activation", digest+".json")
	if err = os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readOpenAIActivation(root, digest); err == nil {
		t.Fatal("accepted content at wrong hash")
	}
	data, _, err := encodeOpenAIActivation(a)
	if err != nil {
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
	if _, err = readOpenAIActivation(root, digest); err == nil {
		t.Fatal("accepted oversize")
	}
}

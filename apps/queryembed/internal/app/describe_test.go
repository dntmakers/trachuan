package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"danny.vn/trachuan/apps/queryembed/internal/bundle"
	"danny.vn/trachuan/apps/queryembed/internal/httpapi"
	"danny.vn/trachuan/apps/queryembed/internal/onnx"
	"danny.vn/trachuan/internal/embedding"
)

func TestRun_DescribeWithoutWeights(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "bundle", "testdata", "query-equivalence.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Full           bundle.Manifest  `json:"full"`
		Query          bundle.Manifest  `json:"query"`
		TokenizerPaths []string         `json:"tokenizer_paths"`
		Versions       bundle.Versions  `json:"versions"`
		Recipe         embedding.Recipe `json:"recipe"`
		SHA256         string           `json:"sha256"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, m := range []bundle.Manifest{fixture.Full, fixture.Query} {
		var paths []string
		for _, f := range bundle.TokenizerFiles(m) {
			paths = append(paths, f.Path)
		}
		if !reflect.DeepEqual(paths, fixture.TokenizerPaths) {
			t.Fatalf("tokenizer selection = %v, want %v", paths, fixture.TokenizerPaths)
		}
		dir := t.TempDir()
		data, err = json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "bundle.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		n := Natives{
			OpenTokenizer: func(string) (httpapi.Tokenizer, io.Closer, error) { panic("tokenizer opened") },
			OpenModel:     func([]byte, onnx.Options) (httpapi.Runtime, int, io.Closer, error) { panic("model opened") },
			DescribeVersions: func(path string) (bundle.Versions, error) {
				if path != "test-library" {
					t.Fatalf("library path = %q", path)
				}
				return fixture.Versions, nil
			},
		}
		var out, stderr bytes.Buffer
		listen := func(string, string) (net.Listener, error) { panic("listener opened") }
		got := runOutput(context.Background(), []string{"--model-dir", dir, "--ort-lib", "test-library", "--describe-recipe"}, &out, &stderr, n, listen, nil)
		if got != 0 {
			t.Fatalf("description exit code = %d: %s", got, stderr.String())
		}
		var result struct {
			Recipe embedding.Recipe `json:"recipe"`
			SHA256 string           `json:"sha256"`
		}
		if err = json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Recipe != fixture.Recipe || result.SHA256 != fixture.SHA256 || result.Recipe.Hash() != fixture.SHA256 {
			t.Fatalf("unexpected description: %+v", result)
		}
	}
}

func TestRun_DescribeErrors(t *testing.T) {
	dir := filepath.Join("..", "bundle", "testdata")
	for _, tc := range []struct {
		name, dir string
		versions  func(string) (bundle.Versions, error)
		out       io.Writer
	}{
		{"missing metadata", t.TempDir(), func(string) (bundle.Versions, error) { panic("library initialized") }, io.Discard},
		{"library failure", dir, func(string) (bundle.Versions, error) { return bundle.Versions{}, errors.New("failure") }, io.Discard},
		{"output failure", dir, func(string) (bundle.Versions, error) { return bundle.Versions{}, nil }, errorWriter{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			got := RunWithOutput(context.Background(), []string{"--model-dir", tc.dir, "--ort-lib", "test", "--describe-recipe"}, tc.out, &stderr, Natives{DescribeVersions: tc.versions})
			if got != 1 || stderr.Len() == 0 {
				t.Fatalf("exit=%d stderr=%q", got, stderr.String())
			}
		})
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, errors.New("failure") }

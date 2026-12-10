package classify

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReadStore_AdmitsOnlyExactMarkerStagingFiles(t *testing.T) {
	ctx := context.Background()
	r, _, _, o := screenFixture(t)
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(r.IntentDir, ".batch-response-contract-0123456789abcdef")
	if err := os.WriteFile(staging, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.readStore(); err != nil {
		t.Fatalf("a marker staging file refused: %v", err)
	}
	if err := os.Remove(staging); err != nil {
		t.Fatal(err)
	}
	for name, create := range map[string]func(string) error{
		".batch-response-contract-0123456789abcdef": func(path string) error { return os.Mkdir(path, 0700) },
		".batch-response-contract-notes":            func(path string) error { return os.WriteFile(path, nil, 0600) },
		".batch-response-contract-0123456789ABCDEF": func(path string) error { return os.WriteFile(path, nil, 0600) },
		".batch-response-contract-0123456789abcde":  func(path string) error { return os.WriteFile(path, nil, 0600) },
	} {
		path := filepath.Join(r.IntentDir, name)
		if err := create(path); err != nil {
			t.Fatal(err)
		}
		if _, err := r.readStore(); err == nil {
			t.Fatalf("%s admitted", name)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

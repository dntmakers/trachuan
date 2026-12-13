package sgreplay

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
)

func TestReplay_InterruptedWithoutBaseline(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pages := filepath.Join(dir, "pages")
	root := filepath.Join(dir, "sso-v1")
	if err = os.Mkdir(pages, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"a.html": "one", "b.html": "two"} {
		if err = os.WriteFile(filepath.Join(pages, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	inv, err := freeze(ctx, pages)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sgcache.Open(root, "trials", "resume")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Put(ctx, []byte("one")); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = run(cancelled, inv, nil, store, 2); err == nil {
		t.Fatal("accepted interrupted replay")
	}
	store, err = sgcache.Open(root, "trials", "resume")
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := run(ctx, inv, nil, store, 2)
	if err != nil {
		t.Fatal(err)
	}
	clean, err := sgcache.Open(root, "trials", "clean")
	if err != nil {
		t.Fatal(err)
	}
	reference, err := run(ctx, inv, nil, clean, 2)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.SourceReads != 2 || resumed.Digest != reference.Digest {
		t.Fatalf("resume: %+v; clean: %+v", resumed, reference)
	}
}

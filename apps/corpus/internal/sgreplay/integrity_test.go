package sgreplay

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
)

func TestRun_ChangedAndMissing(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.html")
	if err = os.WriteFile(file, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	inv, err := freeze(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := sgcache.Open(root, "trials", "test")
	if err != nil {
		t.Fatal(err)
	}
	prior := map[string]page{inv.pages[0].name: inv.pages[0]}
	mode, err := run(context.Background(), inv, prior, store, 1)
	if err != nil || mode.SourceReads != 1 || mode.CacheReads != 2 {
		t.Fatalf("missing cache: %+v %v", mode, err)
	}
	object := filepath.Join(root, "trials", "test", "objects", inv.pages[0].hash)
	if err = os.WriteFile(object, []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = run(context.Background(), inv, prior, store, 1); err == nil {
		t.Fatal("accepted corrupt cache")
	}
	if err = os.WriteFile(file, []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = run(context.Background(), inv, nil, store, 1); err == nil {
		t.Fatal("accepted changed bytes")
	}
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err = run(context.Background(), inv, nil, store, 1); err == nil {
		t.Fatal("accepted missing page")
	}
}

package sgcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func testRoot(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestStore_Isolation(t *testing.T) {
	root := testRoot(t)
	prod, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	trial, err := Open(root, "trials", "trial-1")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := trial.Put(context.Background(), []byte("trial"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prod.Read(context.Background(), ref); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("production read: %v", err)
	}
	for _, tc := range [][2]string{{"production", "x"}, {"trials", "../x"}, {"fixtures", "-bad"}, {"unknown", "x"}} {
		if _, err := Open(root, tc[0], tc[1]); err == nil {
			t.Errorf("Open(%q,%q) succeeded", tc[0], tc[1])
		}
	}
}

func TestObject_Corrupt(t *testing.T) {
	root := testRoot(t)
	store, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "production", "objects", ref.SHA256)
	if err := os.WriteFile(path, []byte("jello"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(context.Background(), ref); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("read: %v", err)
	}
	if _, err := store.Put(context.Background(), []byte("hello")); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("put: %v", err)
	}
}

func TestObject_Concurrent(t *testing.T) {
	store, err := Open(testRoot(t), "production", "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ref, e := store.Put(context.Background(), []byte("hello"))
			if e != nil {
				t.Error(e)
				return
			}
			b, e := store.Read(context.Background(), ref)
			if e != nil || string(b) != "hello" {
				t.Errorf("read %q: %v", b, e)
			}
		}()
	}
	wg.Wait()
}

func TestObject_Cancelled(t *testing.T) {
	store, err := Open(testRoot(t), "production", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Put(ctx, []byte("hello")); !errors.Is(err, context.Canceled) {
		t.Fatalf("put: %v", err)
	}
	if _, err := store.Read(ctx, Ref{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("read: %v", err)
	}
}

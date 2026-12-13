package sgreplay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
)

type changingCache struct {
	put   bool
	reads int
}

func (c *changingCache) Put(_ context.Context, body []byte) (sgcache.Ref, error) {
	c.put = true
	sum := sha256.Sum256(body)
	return sgcache.Ref{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}, nil
}

func (c *changingCache) Read(_ context.Context, _ sgcache.Ref) ([]byte, error) {
	c.reads++
	if c.put {
		return []byte("else"), nil
	}
	return []byte("same"), nil
}

func TestReplay_MixedGroupUsesPostPutRead(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.html", "b.html"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte("same"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	inv, err := freeze(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	store := &changingCache{}
	if _, err = run(context.Background(), inv, map[string]page{inv.pages[0].name: inv.pages[0]}, store, 1); err == nil {
		t.Fatal("accepted changed cache bytes")
	}
	if !store.put || store.reads != 1 {
		t.Fatalf("put=%v reads=%d", store.put, store.reads)
	}
}

func TestReplay_MixedGroupMissingObject(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pages, root := filepath.Join(dir, "pages"), filepath.Join(dir, "sso-v1")
	if err = os.Mkdir(pages, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.html", "b.html"} {
		if err = os.WriteFile(filepath.Join(pages, name), []byte("same"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	inv, err := freeze(context.Background(), pages)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sgcache.Open(root, "trials", "mixed")
	if err != nil {
		t.Fatal(err)
	}
	prior := map[string]page{inv.pages[0].name: inv.pages[0]}
	mode, err := run(context.Background(), inv, prior, store, 2)
	if err != nil {
		t.Fatal(err)
	}
	if mode.SourceReads != 1 || mode.CacheReads != 1 || mode.Digest != digest(inv.pages) {
		t.Fatalf("mixed group: %+v", mode)
	}
}

func TestReplay_OrderedNames(t *testing.T) {
	a, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"z.html", "a.html"} {
		if err = os.WriteFile(filepath.Join(a, name), []byte("same"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.html", "z.html", "new.html"} {
		if err = os.WriteFile(filepath.Join(b, name), []byte("same"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := Replay(context.Background(), a, b, 4)
	if err != nil {
		t.Fatal(err)
	}
	if report.Cold.UniqueDigests != 1 || report.Cold.SourceReads != 1 || report.Incremental.SourceReads != 1 || report.Incremental.CacheReads != 1 || report.Incremental.Digest != report.Clean.Digest || report.Cold.Digest == report.Incremental.Digest {
		t.Fatalf("unexpected result: %+v", report)
	}
}

func TestInventory_VerifyChanges(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.html")
	if err = os.WriteFile(file, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	inv, err := freeze(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = inv.verify(context.Background()); err == nil {
		t.Fatal("accepted same-size change")
	}
}

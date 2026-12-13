package sgreplay

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReplay_Parity(t *testing.T) {
	a, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct{ dir, name, body string }{{a, "a.html", "one"}, {a, "b.html", "one"}, {a, "gone.html", "old"}, {b, "a.html", "two"}, {b, "b.html", "one"}, {b, "new.html", "new"}} {
		if err = os.WriteFile(filepath.Join(f.dir, f.name), []byte(f.body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Replay(context.Background(), a, b, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Offline || r.Cold.Digest != r.Warm.Digest || r.Incremental.Digest != r.Clean.Digest {
		t.Fatalf("parity: %+v", r)
	}
	if r.Cold.SourceReads != 2 || r.Warm.SourceReads != 0 || r.Incremental.SourceReads != 2 || r.Clean.SourceReads != 3 {
		t.Fatalf("reads: %+v", r)
	}
}

func TestReplay_BadInput(t *testing.T) {
	a := t.TempDir()
	if _, err := Replay(context.Background(), a, a, 0); err == nil {
		t.Fatal("accepted workers")
	}
	if _, err := Replay(context.Background(), a, a, 1); err == nil {
		t.Fatal("accepted empty inventory")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Replay(ctx, a, a, 1); err == nil {
		t.Fatal("accepted cancellation")
	}
}

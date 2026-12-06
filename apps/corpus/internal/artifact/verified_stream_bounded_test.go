package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamVerifiedMemberBounded(t *testing.T) {
	dir := extentTempDir(t)
	data := make([]byte, 512*1024)
	for i := range data {
		data[i] = byte(i)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	manifest := []byte(fmt.Sprintf("%s  identity.jsonl\n", digest))
	hash := fmt.Sprintf("%x", sha256.Sum256(manifest))
	if err := os.WriteFile(filepath.Join(dir, manifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "identity.jsonl"), data, 0600); err != nil {
		t.Fatal(err)
	}
	consume := func(r io.Reader) error {
		buf := make([]byte, 37)
		_, err := io.CopyBuffer(io.Discard, r, buf)
		return err
	}
	listed, got, err := StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), consume)
	if err != nil || !listed || got != digest {
		t.Fatalf("listed=%v digest=%s err=%v", listed, got, err)
	}
	if _, _, err = StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), nil); err == nil {
		t.Fatal("accepted nil consumer")
	}
	callbackErr := errors.New("consumer failure")
	listed, got, err = StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), func(io.Reader) error { return callbackErr })
	if listed || got != "" || !errors.Is(err, callbackErr) {
		t.Fatalf("callback result: %v %q %v", listed, got, err)
	}
	_, _, err = StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), func(r io.Reader) error { var b [1]byte; _, e := r.Read(b[:]); return e })
	if err == nil {
		t.Fatal("accepted partial consumer")
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, _, err = StreamVerifiedMemberBounded(ctx, dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), func(r io.Reader) error { cancel(); return consume(r) })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	_, _, err = StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)-1), consume)
	if err == nil {
		t.Fatal("accepted oversized member")
	}
	listed, got, err = StreamVerifiedMemberBounded(context.Background(), dir, "missing", hash, int64(len(manifest)), int64(len(data)), consume)
	if err != nil || listed || got != "" {
		t.Fatalf("absence: listed=%v digest=%s err=%v", listed, got, err)
	}
	moved := filepath.Join(dir, "moved")
	listed, got, err = StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), func(r io.Reader) error {
		if e := os.Rename(filepath.Join(dir, "identity.jsonl"), moved); e != nil {
			return e
		}
		if e := os.WriteFile(filepath.Join(dir, "identity.jsonl"), []byte("replacement"), 0600); e != nil {
			return e
		}
		return consume(r)
	})
	if err != nil || !listed || got != digest {
		t.Fatalf("descriptor replacement: %v", err)
	}
	if err = os.Rename(moved, filepath.Join(dir, "identity.jsonl")); err != nil {
		t.Fatal(err)
	}
	data[0]++
	if err = os.WriteFile(filepath.Join(dir, "identity.jsonl"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = StreamVerifiedMemberBounded(context.Background(), dir, "identity.jsonl", hash, int64(len(manifest)), int64(len(data)), consume); err == nil {
		t.Fatal("accepted modified member")
	}
}

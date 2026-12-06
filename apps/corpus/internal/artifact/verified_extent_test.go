package artifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func extentTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

type failOnceReader struct{}

func (failOnceReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestVerifiedExtent_RetainsReaderFailure(t *testing.T) {
	r := &extentCountingReader{r: failOnceReader{}}
	_, _ = r.Read(make([]byte, 1))
	if r.err != io.ErrUnexpectedEOF {
		t.Fatalf("lost reader failure: %v", r.err)
	}
}

type cancelOnEOF struct{ cancel context.CancelFunc }

func (r cancelOnEOF) Read(p []byte) (int, error) { r.cancel(); p[0] = 'x'; return 1, io.EOF }

func TestVerifiedExtent_RejectsUntrustedPaths(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("value")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if err = os.WriteFile(filepath.Join(dir, "member"), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf("%s  member\n", digest))
	if err = os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(manifest))
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), dir, "member", hash, -1, -1); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"./member", "dir/../member", "dir//member", "member/.", "../member"} {
		if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), dir, name, hash, -1, -1); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	link := filepath.Join(dir, "link")
	if err = os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), link, "member", hash, -1, -1); err == nil {
		t.Fatal("accepted symlink directory")
	}
	child := filepath.Join(dir, "child")
	if err = os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(child, "member"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(child, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), child, "member", hash, -1, -1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), filepath.Join(link, "child"), "member", hash, -1, -1); err == nil {
		t.Fatal("accepted symlink ancestor")
	}
	t.Chdir(dir)
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), "child", "member", hash, -1, -1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), "child/..", "member", hash, -1, -1); err == nil {
		t.Fatal("accepted parent directory component")
	}
}

func TestVerifiedExtent_CancelOnFinalRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &extentContextReader{ctx: ctx, r: cancelOnEOF{cancel: cancel}}
	n, err := io.Copy(io.Discard, r)
	if n != 1 || err != context.Canceled {
		t.Fatalf("bytes=%d err=%v", n, err)
	}
}

func TestVerifiedExtent_BoundsGrowth(t *testing.T) {
	dir := extentTempDir(t)
	data := []byte("original")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := os.WriteFile(filepath.Join(dir, "member"), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf("%s  member\n", digest))
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	manifestHash := fmt.Sprintf("%x", sha256.Sum256(manifest))
	var consumed int64
	_, _, err := StreamVerifiedMemberExtent(context.Background(), dir, "member", manifestHash, 1<<20, func(r io.Reader) error {
		buf := make([]byte, 1)
		n, readErr := r.Read(buf)
		consumed += int64(n)
		if readErr != nil {
			return readErr
		}
		f, openErr := os.OpenFile(filepath.Join(dir, "member"), os.O_APPEND|os.O_WRONLY, 0)
		if openErr != nil {
			return openErr
		}
		_, writeErr := io.WriteString(f, strings.Repeat("x", 10000))
		if closeErr := f.Close(); writeErr == nil {
			writeErr = closeErr
		}
		if writeErr != nil {
			return writeErr
		}
		n2, copyErr := io.Copy(io.Discard, r)
		consumed += n2
		return copyErr
	})
	if err == nil || consumed > int64(len(data))+1 {
		t.Fatalf("growth accepted or unbounded: consumed=%d err=%v", consumed, err)
	}
}

func TestVerifiedExtent_RejectsSymlinkAndTruncation(t *testing.T) {
	dir := extentTempDir(t)
	data := []byte("synthetic")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	path := filepath.Join(dir, "member")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf("%s  member\n", digest))
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	manifestHash := fmt.Sprintf("%x", sha256.Sum256(manifest))
	_, _, err := StreamVerifiedMemberExtent(context.Background(), dir, "member", manifestHash, -1, func(r io.Reader) error {
		if truncateErr := os.Truncate(path, 1); truncateErr != nil {
			return truncateErr
		}
		_, copyErr := io.Copy(io.Discard, r)
		return copyErr
	})
	if err == nil {
		t.Fatal("accepted truncated member")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("MANIFEST.sha256", path); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, -1, -1); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestVerifiedExtent_ManifestLimit(t *testing.T) {
	dir := extentTempDir(t)
	data := []byte("value")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := os.WriteFile(filepath.Join(dir, "member"), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf("%s  member\n", digest))
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	manifestHash := fmt.Sprintf("%x", sha256.Sum256(manifest))
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, int64(len(manifest)), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, int64(len(manifest))-1, int64(len(data))); err == nil {
		t.Fatal("accepted oversized manifest")
	}
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, -1, -1); err != nil {
		t.Fatal(err)
	}
	manifest = append(manifest, []byte(strings.Repeat("\n", (1<<20)-len(manifest)))...)
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	manifestHash = fmt.Sprintf("%x", sha256.Sum256(manifest))
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, 1<<20, int64(len(data))); err != nil {
		t.Fatal(err)
	}
	manifest = append(manifest, '\n')
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	manifestHash = fmt.Sprintf("%x", sha256.Sum256(manifest))
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, 1<<20, int64(len(data))); err == nil {
		t.Fatal("accepted manifest above 1 MiB")
	}
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", manifestHash, -1, -1); err != nil {
		t.Fatal(err)
	}
}

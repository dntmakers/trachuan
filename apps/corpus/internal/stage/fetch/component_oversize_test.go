package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type cancelAfterRead struct {
	cancel context.CancelFunc
	final  bool
}

func (r cancelAfterRead) Read(data []byte) (int, error) {
	r.cancel()
	data[0] = 'x'
	if r.final {
		return 1, io.EOF
	}
	return 1, nil
}

func TestComponentOversize_CancelOnFinalRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &componentContextReader{ctx: ctx, reader: cancelAfterRead{cancel: cancel, final: true}}
	n, err := io.Copy(io.Discard, reader)
	if n != 1 || err != context.Canceled {
		t.Fatalf("bytes=%d err=%v", n, err)
	}
}

func TestComponentOversize_CancelDuringStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &componentContextReader{ctx: ctx, reader: cancelAfterRead{cancel: cancel}}
	n, err := io.Copy(io.Discard, reader)
	if n != 1 || err != context.Canceled {
		t.Fatalf("bytes=%d err=%v", n, err)
	}
}

func TestComponentOversize_ActualSizeAndIntegrity(t *testing.T) {
	dir := componentTempDir(t)
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.CreateTemp(filepath.Join(dir, "files"), "member")
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Truncate(50_000_001); err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	path := filepath.Join(dir, "files", digest)
	if err = os.Rename(file.Name(), path); err != nil {
		t.Fatal(err)
	}
	manifestBytes := []byte(fmt.Sprintf("%s  files/%s\n", digest, digest))
	if err = os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("%x", sha256.Sum256(manifestBytes))
	member := json.RawMessage(fmt.Sprintf(`{"role":"transcription","source_name":"text.html","fields":{"Name":"text.html","SHA256":"%s","Size":1},"content_sha256":null}`, digest))
	selection := verifiedComponentSelection{Source: "html_transcription", FileName: "text.html", FileSHA256: digest}
	doc := &Document{Files: []DocumentFile{{Name: "text.html", SHA256: digest, Size: 1}}}
	if err = verifyOversizeTranscription(member, selection, doc, dir, manifest); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = verifyOversizeTranscriptionContext(ctx, member, selection, doc, dir, manifest); err == nil {
		t.Fatal("accepted cancelled verification")
	}
	if err = os.Truncate(path, 1); err != nil {
		t.Fatal(err)
	}
	if err = verifyOversizeTranscription(member, selection, doc, dir, manifest); err == nil {
		t.Fatal("accepted changed verified member")
	}
}

func TestComponentOversize_VerifiesMemberAndDeclaredSize(t *testing.T) {
	content := "small synthetic html"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	dir := componentTempDir(t)
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", digest), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	manifestBytes := []byte(fmt.Sprintf("%s  files/%s\n", digest, digest))
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("%x", sha256.Sum256(manifestBytes))
	member := json.RawMessage(fmt.Sprintf(`{"role":"transcription","source_name":"text.html","fields":{"Name":"text.html","SHA256":"%s","Size":50000001},"content_sha256":null}`, digest))
	selection := verifiedComponentSelection{Source: "html_transcription", FileName: "text.html", FileSHA256: digest}
	doc := &Document{Files: []DocumentFile{{Name: "text.html", SHA256: digest, Size: 50000001}}}
	if err := verifyOversizeTranscription(member, selection, doc, dir, manifest); err != nil {
		t.Fatal(err)
	}
	doc.Files[0].Size = 1
	if err := verifyOversizeTranscription(member, selection, doc, dir, manifest); err == nil {
		t.Fatal("accepted mismatched declared size")
	}
	underLimit := json.RawMessage(fmt.Sprintf(`{"role":"transcription","source_name":"text.html","fields":{"Name":"text.html","SHA256":"%s","Size":1},"content_sha256":null}`, digest))
	if err := verifyOversizeTranscription(underLimit, selection, doc, dir, manifest); err == nil {
		t.Fatal("accepted unread under-limit member")
	}
	if err := verifyOversizeTranscription(member, selection, doc, dir, "bad"); err == nil {
		t.Fatal("accepted unverified manifest")
	}
}

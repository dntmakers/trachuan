package artifact

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type countingReader struct {
	r io.Reader
	n int
}

func (r *countingReader) Read(p []byte) (int, error) { n, err := r.r.Read(p); r.n += n; return n, err }

func TestReadSizedVerifiedStopsAtVerifiedLength(t *testing.T) {
	r := &countingReader{r: strings.NewReader(strings.Repeat("x", 100))}
	if _, err := readSizedVerified(r, "", 5); err == nil || r.n != 6 {
		t.Fatalf("read %d bytes, error %v", r.n, err)
	}
}

func TestVerifyWithMemberSizes_ChecksManifestFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, manifestName), []byte("not a manifest"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := VerifyWithMemberSizes(dir, strings.Repeat("0", 64))
	if !errors.Is(err, ErrManifestHashMismatch) {
		t.Fatalf("manifest was not authenticated first: %v", err)
	}
	forged := strings.Repeat("1", 64) + "  missing\n"
	if err = os.WriteFile(filepath.Join(dir, manifestName), []byte(forged), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = VerifyWithMemberSizes(dir, strings.Repeat("0", 64))
	if !errors.Is(err, ErrManifestHashMismatch) {
		t.Fatalf("missing member reached before manifest authentication: %v", err)
	}
}

func TestVerifiedMemberSizeBoundsReplacement(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "findings.json"), []byte("short"), 0600); err != nil {
		t.Fatal(err)
	}
	manifestData, err := manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, manifestName), manifestData, 0600); err != nil {
		t.Fatal(err)
	}
	_, members, sizes, err := VerifyWithMemberSizes(dir, hash(string(manifestData)))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, manifestName), []byte("replaced manifest"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := ReadSizedVerifiedMember(dir, "findings.json", members["findings.json"], sizes["findings.json"])
	if err != nil || string(data) != "short" {
		t.Fatalf("verified member: %v", err)
	}
	if err = os.WriteFile(filepath.Join(dir, "findings.json"), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadSizedVerifiedMember(dir, "findings.json", members["findings.json"], sizes["findings.json"]); err == nil {
		t.Fatal("accepted same-size replacement")
	}
	if err = os.WriteFile(filepath.Join(dir, "findings.json"), []byte("much longer than before"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadSizedVerifiedMember(dir, "findings.json", members["findings.json"], sizes["findings.json"]); err == nil {
		t.Fatal("accepted larger replacement")
	}
}

func TestVerifyWithMembers(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "file"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, manifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	hash, members, err := VerifyWithMembers(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldHash, err := Verify(dir)
	if err != nil || oldHash != hash {
		t.Fatalf("verify hashes differ: %s %s %v", hash, oldHash, err)
	}
	if len(members) != 1 || members["nested/file"] != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatalf("members: %#v", members)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "file"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyWithMembers(dir); err == nil {
		t.Fatal("accepted corrupt member")
	}
}

func TestReadVerifiedFile(t *testing.T) {
	dir := t.TempDir()
	data := []byte("verified content")
	if err := os.WriteFile(filepath.Join(dir, "file"), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifestData, err := manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, manifestName), manifestData, 0600); err != nil {
		t.Fatal(err)
	}
	hash, err := Verify(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadVerifiedFile(dir, "file", hash, 64)
	if err != nil || string(got) != string(data) {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err = ReadVerifiedFile(dir, "file", hash, 2); err == nil {
		t.Fatal("accepted oversized file")
	}
	if _, err = ReadVerifiedFile(dir, "file", "wrong", 64); err == nil {
		t.Fatal("accepted wrong manifest hash")
	}
	if err = os.WriteFile(filepath.Join(dir, "file"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadVerifiedFile(dir, "file", hash, 64); err == nil {
		t.Fatal("accepted corrupt file")
	}
}

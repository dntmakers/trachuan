package fetch

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/source"
)

func TestAppendixParserEvidence_UnreadableAndCancelled(t *testing.T) {
	data := []byte("not a DOCX archive")
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	store := artifact.Store{Root: componentTempDir(t)}
	art, err := store.PublishContent(context.Background(), "fetch", strings.Repeat("a", 64), func(dir string) error {
		if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "files", hash), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	registration := source.DOCXAppendix{Key: "vn:vbpl:1", ID: "sample", Title: "Title", FileSHA256: hash}
	proof, err := parseAppendixEvidence(context.Background(), store.Abs(art.Path), art.SHA256, registration, docx.ParserRecipeSHA256, 1)
	if err != nil || proof.State != "unreadable" || len(proof.Units) != 0 {
		t.Fatalf("proof=%+v err=%v", proof, err)
	}
	if _, err = parseAppendixEvidence(context.Background(), store.Abs(art.Path), art.SHA256, registration, docx.ParserRecipeSHA256, 1, 0); err == nil {
		t.Fatal("accepted manifest above configured limit")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = parseAppendixEvidence(ctx, store.Abs(art.Path), art.SHA256, registration, docx.ParserRecipeSHA256, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error=%v", err)
	}
}

func TestAppendixParserEvidence_VerifiedBytes(t *testing.T) {
	data := syntheticDOCX(t)
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	store := artifact.Store{Root: componentTempDir(t)}
	art, err := store.PublishContent(context.Background(), "fetch", strings.Repeat("a", 64), func(dir string) error {
		if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "files", hash), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	registration := source.DOCXAppendix{Key: "vn:vbpl:1", ID: "sample", Title: "Title", FileSHA256: hash}
	proof, err := parseAppendixEvidence(context.Background(), store.Abs(art.Path), art.SHA256, registration, docx.ParserRecipeSHA256, 8)
	if err != nil || proof.State != "served" || len(proof.Units) != 3 || proof.Units[0].Provision.Ordinal != 8 || proof.Units[1].Provision.Path != "appendix-sample/doan-2" || proof.Units[1].Provision.Ordinal != 1 || proof.Units[2].Provision.Ordinal != 2 {
		t.Fatalf("proof=%+v err=%v", proof, err)
	}
	if err = os.WriteFile(filepath.Join(store.Abs(art.Path), "files", hash), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = parseAppendixEvidence(context.Background(), store.Abs(art.Path), art.SHA256, registration, docx.ParserRecipeSHA256, 8); err == nil {
		t.Fatal("accepted corrupted fetched blob")
	}
	if _, err = parseAppendixEvidence(context.Background(), store.Abs(art.Path), art.SHA256, registration, strings.Repeat("b", 64), 8); err == nil {
		t.Fatal("accepted unknown parser recipe")
	}
}

func syntheticDOCX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p/><w:p><w:r><w:t>synthetic</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>x</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>y</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`,
	} {
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

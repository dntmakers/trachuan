package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func verifiedDocumentFixture(t *testing.T, secondary bool) (string, string, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{}
	key := "vn:vbpl:1"
	if !secondary {
		entries["detail.json"] = []byte(`{"data":{"id":"1","title":"synthetic"}}`)
		entries["files.json"] = []byte(`[]`)
	} else {
		key = "vn:chinhphu:1"
		url := "https://example.invalid/document/1"
		meta, _ := json.Marshal(secondaryMetadata{Version: 1, SourceID: "1", SourceURL: url, Occurrences: []secondaryOccurrence{}, Attachments: []secondaryAttachment{}})
		html := []byte("synthetic")
		doc := secondaryDocument{Key: key, Country: "vn", Source: "chinhphu", SourceID: "1", Title: "synthetic", SourceURL: &url, IdentityEvidence: []evidenceRef{{Path: "detail.html", SHA256: hashBytes(html)}, {Path: "metadata.json", SHA256: hashBytes(meta)}}}
		entries["document.json"], _ = json.Marshal(secondaryDocumentEnvelope{Version: 2, Document: doc})
		entries["files.json"], _ = json.Marshal(secondaryFiles{Version: 2, Files: []secondaryFile{}})
		entries["metadata.json"] = meta
		entries["detail.html"] = html
	}
	var lines []string
	for name, data := range entries {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, fmt.Sprintf("%s  %s\n", hashBytes(data), name))
	}
	sort.Strings(lines)
	manifest := []byte(strings.Join(lines, ""))
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, key, hashBytes(manifest)
}

func resealDocumentFixture(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "MANIFEST.sha256")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(manifest), hashBytes(old)+"  "+name, hashBytes(data)+"  "+name, 1)
	if changed == string(manifest) {
		t.Fatal("member not listed")
	}
	if err = os.WriteFile(manifestPath, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	return hashBytes([]byte(changed))
}

func TestReadVerifiedDocument_IdentityEvidence(t *testing.T) {
	dir, key, _ := verifiedDocumentFixture(t, true)
	path := filepath.Join(dir, "document.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc secondaryDocumentEnvelope
	if err = json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Document.IdentityEvidence[0].SHA256 = strings.Repeat("0", 64)
	data, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	hash := resealDocumentFixture(t, dir, "document.json", data)
	if _, err = ReadVerifiedDocument(context.Background(), dir, key, hash, stage.ExtractRecordComponents); err == nil {
		t.Fatal("accepted wrong HTML identity hash")
	}
}

func TestReadVerifiedDocument_MixedSource(t *testing.T) {
	for _, secondary := range []bool{false, true} {
		t.Run(fmt.Sprint(secondary), func(t *testing.T) {
			dir, key, _ := verifiedDocumentFixture(t, secondary)
			name := "document.json"
			if secondary {
				name = "detail.json"
			}
			data := []byte(`{}`)
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(dir, "MANIFEST.sha256")
			manifest, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(manifest), "\n"), "\n")
			lines = append(lines, fmt.Sprintf("%s  %s", hashBytes(data), name))
			sort.Strings(lines)
			manifest = []byte(strings.Join(lines, "\n") + "\n")
			if err = os.WriteFile(manifestPath, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			hash := hashBytes(manifest)
			if _, err := ReadVerifiedDocument(context.Background(), dir, key, hash, stage.ExtractRecordComponents); err == nil {
				t.Fatal("accepted mixed source")
			}
		})
	}
}

func TestReadVerifiedDocument_FileBinding(t *testing.T) {
	for _, secondary := range []bool{false, true} {
		t.Run(fmt.Sprint(secondary), func(t *testing.T) {
			dir, key, _ := verifiedDocumentFixture(t, secondary)
			payload := []byte("synthetic file")
			digest := hashBytes(payload)
			var data []byte
			var err error
			if secondary {
				url := "https://example.invalid/file"
				data, err = json.Marshal(secondaryFiles{Version: 2, Files: []secondaryFile{{Source: "chinhphu", Name: "file", SHA256: digest, Size: int64(len(payload)), Path: "files/" + digest, URL: &url, Role: "main"}}})
			} else {
				data, err = json.Marshal([]file{{Name: "file", SHA256: digest, Size: int64(len(payload))}})
			}
			if err != nil {
				t.Fatal(err)
			}
			_ = resealDocumentFixture(t, dir, "files.json", data)
			if err = os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "files", digest), payload, 0600); err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(dir, "MANIFEST.sha256")
			manifest, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(manifest), "\n"), "\n")
			lines = append(lines, fmt.Sprintf("%s  files/%s", digest, digest))
			sort.Strings(lines)
			manifest = []byte(strings.Join(lines, "\n") + "\n")
			if err = os.WriteFile(manifestPath, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key, hashBytes(manifest), stage.ExtractRecordComponents); err != nil {
				t.Fatalf("valid file: %v", err)
			}
			data = []byte(strings.Replace(string(data), fmt.Sprintf(`"size":%d`, len(payload)), fmt.Sprintf(`"size":%d`, len(payload)+1), 1))
			hash := resealDocumentFixture(t, dir, "files.json", data)
			doc, err := ReadVerifiedDocument(context.Background(), dir, key, hash, stage.ExtractRecordComponents)
			if secondary && err == nil {
				t.Fatal("accepted wrong secondary file size")
			}
			if !secondary && (err != nil || len(doc.Files) != 1 || doc.Files[0].Size != int64(len(payload)+1)) {
				t.Fatalf("VBPL declared size: doc=%+v err=%v", doc, err)
			}
		})
	}
}

func TestReadVerifiedDocument_VBPLSizeStraddles(t *testing.T) {
	for _, tc := range []struct {
		name             string
		declared, actual int64
	}{
		{"declared above", 50_000_001, 1},
		{"actual above", 1, 50_000_001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, key, _ := verifiedDocumentFixture(t, false)
			path := filepath.Join(dir, "scratch")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.Truncate(tc.actual); err != nil {
				t.Fatal(err)
			}
			h := sha256.New()
			if _, err = io.Copy(h, f); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			digest := fmt.Sprintf("%x", h.Sum(nil))
			if err = os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.Rename(path, filepath.Join(dir, "files", digest)); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal([]file{{Name: "1_content.html", SHA256: digest, Size: tc.declared}})
			if err != nil {
				t.Fatal(err)
			}
			_ = resealDocumentFixture(t, dir, "files.json", data)
			manifestPath := filepath.Join(dir, "MANIFEST.sha256")
			manifest, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(manifest), "\n"), "\n")
			lines = append(lines, fmt.Sprintf("%s  files/%s", digest, digest))
			sort.Strings(lines)
			manifest = []byte(strings.Join(lines, "\n") + "\n")
			if err = os.WriteFile(manifestPath, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			for _, contract := range []string{stage.ExtractRecordComponents, stage.ExtractRecordComponentsV2} {
				doc, readErr := ReadVerifiedDocument(context.Background(), dir, key, hashBytes(manifest), contract)
				if readErr != nil || len(doc.Files) != 1 || doc.Files[0].Size != tc.declared {
					t.Fatalf("%s doc=%+v err=%v", contract, doc, readErr)
				}
			}
		})
	}
}

func TestReadVerifiedDocument_ContractManifestLimits(t *testing.T) {
	for _, secondary := range []bool{false, true} {
		t.Run(fmt.Sprint(secondary), func(t *testing.T) {
			dir, key, _ := verifiedDocumentFixture(t, secondary)
			path := filepath.Join(dir, "MANIFEST.sha256")
			manifest, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			manifest = append(manifest, []byte(strings.Repeat("\n", int(ComponentFetchManifestLimit)-len(manifest)))...)
			if err = os.WriteFile(path, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			for _, contract := range []string{stage.ExtractRecordComponents, stage.ExtractRecordComponentsV2} {
				if _, err = ReadVerifiedDocument(context.Background(), dir, key, hashBytes(manifest), contract); err != nil {
					t.Fatalf("%s at boundary: %v", contract, err)
				}
			}
			manifest = append(manifest, '\n')
			if err = os.WriteFile(path, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key, hashBytes(manifest), stage.ExtractRecordComponents); err != nil {
				t.Fatalf("legacy over boundary: %v", err)
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key, hashBytes(manifest), stage.ExtractRecordComponentsV2); err == nil {
				t.Fatal("accepted oversized /2 manifest")
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key, hashBytes(manifest), "unknown"); err == nil {
				t.Fatal("accepted unknown contract")
			}
		})
	}
}

func TestReadVerifiedDocument_ExplicitLimits(t *testing.T) {
	dir, key, hash := verifiedDocumentFixture(t, false)
	manifest, err := os.Stat(filepath.Join(dir, "MANIFEST.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readVerifiedDocumentLimits(context.Background(), dir, key, hash, manifest.Size(), 1024); err != nil {
		t.Fatalf("valid limits: %v", err)
	}
	if _, err = readVerifiedDocumentLimits(context.Background(), dir, key, hash, manifest.Size()-1, 1024); err == nil {
		t.Fatal("accepted oversized manifest")
	}
	if _, err = readVerifiedDocumentLimits(context.Background(), dir, key, hash, manifest.Size(), 1); err == nil {
		t.Fatal("accepted oversized metadata")
	}
}

func TestReadVerifiedDocument_Metadata(t *testing.T) {
	for _, secondary := range []bool{false, true} {
		t.Run(fmt.Sprint(secondary), func(t *testing.T) {
			dir, key, hash := verifiedDocumentFixture(t, secondary)
			legacy, err := ReadDocument(dir, key)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ReadVerifiedDocument(context.Background(), dir, key, hash, stage.ExtractRecordComponents)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, legacy) {
				t.Fatalf("got %+v, want %+v", got, legacy)
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key+"wrong", hash, stage.ExtractRecordComponents); err == nil {
				t.Fatal("accepted wrong identity")
			}
			name := "detail.json"
			if secondary {
				name = "document.json"
			}
			if err = os.WriteFile(filepath.Join(dir, name), []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key, hash, stage.ExtractRecordComponents); err == nil {
				t.Fatal("accepted tampered metadata")
			}
			dir, key, hash = verifiedDocumentFixture(t, secondary)
			if err = os.Remove(filepath.Join(dir, "files.json")); err != nil {
				t.Fatal(err)
			}
			if _, err = ReadVerifiedDocument(context.Background(), dir, key, hash, stage.ExtractRecordComponents); err == nil {
				t.Fatal("accepted missing metadata")
			}
		})
	}
}

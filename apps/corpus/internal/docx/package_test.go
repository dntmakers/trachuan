package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"
)

type member struct{ name, text string }

type rawMember struct {
	header zip.FileHeader
	data   []byte
}

func makeZIP(t *testing.T, members []member, raw ...rawMember) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, m := range members {
		f, err := w.Create(m.name)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Write([]byte(m.text))
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range raw {
		header := m.header
		f, err := w.CreateRaw(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(m.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func validMembers() []member {
	return []member{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body/></w:document>`},
	}
}

func admit(ctx context.Context, b []byte) ([]byte, error) {
	return readPackage(ctx, bytes.NewReader(b), int64(len(b)))
}

func TestPackageAdmission(t *testing.T) {
	tests := []struct {
		name   string
		change func([]member) []member
		valid  bool
	}{
		{"ordinary", func(m []member) []member { return m }, true},
		{"selected relationships", func(m []member) []member {
			return append(m, member{"word/_rels/document.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"/>`})
		}, true},
		{"traversal", func(m []member) []member { return append(m, member{"../evil", "x"}) }, false},
		{"absolute", func(m []member) []member { return append(m, member{"/evil", "x"}) }, false},
		{"backslash", func(m []member) []member { return append(m, member{`word\evil`, "x"}) }, false},
		{"noncanonical", func(m []member) []member { return append(m, member{"word/../evil", "x"}) }, false},
		{"duplicate", func(m []member) []member { return append(m, m[2]) }, false},
		{"external main", func(m []member) []member {
			m[1].text = strings.Replace(m[1].text, `Target="word/document.xml"`, `Target="word/document.xml" TargetMode="External"`, 1)
			return m
		}, false},
		{"duplicate main", func(m []member) []member {
			m[1].text = strings.Replace(m[1].text, `</Relationships>`, `<Relationship Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`, 1)
			return m
		}, false},
		{"macro", func(m []member) []member {
			m[0].text = strings.Replace(m[0].text, `</Types>`, `<Default Extension="bin" ContentType="application/vnd.ms-office.vbaProject"/></Types>`, 1)
			return m
		}, false},
		{"strict word namespace", func(m []member) []member {
			m[2].text = strings.Replace(m[2].text, wordNamespace, "http://purl.oclc.org/ooxml/wordprocessingml/main", 1)
			return m
		}, false},
		{"wrong content type", func(m []member) []member {
			m[0].text = strings.Replace(m[0].text, mainContentType, "text/xml", 1)
			return m
		}, false},
		{"missing document", func(m []member) []member { return m[:2] }, false},
		{"too many members", func(m []member) []member {
			for i := 0; i < 4094; i++ {
				m = append(m, member{fmt.Sprintf("extra/%d", i), ""})
			}
			return m
		}, false},
		{"decompressed overflow", func(m []member) []member { m[2].text += strings.Repeat("x", maxPackageBytes); return m }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := makeZIP(t, tt.change(validMembers()))
			got, err := admit(context.Background(), b)
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v, err=%v", tt.valid, err)
			}
			if tt.valid && string(got) != validMembers()[2].text {
				t.Fatal("wrong selected document")
			}
		})
	}
}

func TestPackageRejectsCorruptionAndEncryption(t *testing.T) {
	b := makeZIP(t, validMembers())
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	offset, err := z.File[2].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	corrupted := bytes.Clone(b)
	corrupted[offset] ^= 0xff
	if _, err = admit(context.Background(), corrupted); err == nil {
		t.Fatal("accepted corrupt member")
	}
	if _, err = admit(context.Background(), b[:len(b)-5]); err == nil {
		t.Fatal("accepted truncated package")
	}
	encrypted := bytes.Clone(b)
	central := bytes.Index(encrypted, []byte{'P', 'K', 1, 2})
	if central < 0 {
		t.Fatal("missing central directory")
	}
	flags := binary.LittleEndian.Uint16(encrypted[central+8:])
	binary.LittleEndian.PutUint16(encrypted[central+8:], flags|1)
	if _, err = admit(context.Background(), encrypted); err == nil {
		t.Fatal("accepted encrypted member")
	}
}

func TestPackageChecksum(t *testing.T) {
	m := validMembers()
	doc := []byte(m[2].text)
	tests := []struct {
		name  string
		crc   uint32
		valid bool
	}{
		{"matching", crc32.ChecksumIEEE(doc), true},
		{"zero without data descriptor", 0, false},
		{"mismatched", crc32.ChecksumIEEE(doc) ^ 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := makeZIP(t, m[:2], rawMember{
				header: zip.FileHeader{Name: m[2].name, Method: zip.Store, CRC32: tt.crc, CompressedSize64: uint64(len(doc)), UncompressedSize64: uint64(len(doc))},
				data:   doc,
			})
			if _, err := admit(context.Background(), b); (err == nil) != tt.valid {
				t.Fatalf("valid=%v, err=%v", tt.valid, err)
			}
		})
	}
}

func TestPackageCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := admit(ctx, makeZIP(t, validMembers()))
	if err != context.Canceled {
		t.Fatalf("got %v", err)
	}
}

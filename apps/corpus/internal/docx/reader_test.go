package docx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestIdentityGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/appendix-node-identity.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Anchor       string `json:"anchor"`
		FileSHA256   string `json:"file_sha256"`
		Text         string `json:"text"`
		CanonicalHex string `json:"canonical_hex"`
		NodeID       string `json:"node_id"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		b := identityJSON(c.Anchor, c.FileSHA256, c.Text)
		if hex.EncodeToString(b) != c.CanonicalHex || nodeID(c.Anchor, c.FileSHA256, c.Text) != c.NodeID {
			t.Fatalf("identity mismatch for %q", c.Anchor)
		}
	}
}

func TestReadAppendixUnits(t *testing.T) {
	m := validMembers()
	m[2].text = string(document(`<w:p/><w:p><w:r><w:t> e&#x301; </w:t><w:tab/><w:t>A</w:t><w:br/><w:t>B</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>a|b</w:t></w:r></w:p><w:p/></w:tc><w:tc><w:p/><w:p><w:r><w:t>c</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`))
	b := makeZIP(t, m)
	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	units, err := ReadAppendix(context.Background(), bytes.NewReader(b), int64(len(b)), "sample", "  Tiêu  đề ", hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 3 {
		t.Fatalf("units: %#v", units)
	}
	if units[0].Anchor != "appendix-sample" || units[0].Text != "Tiêu đề" || units[0].Heading != "Tiêu đề" || units[0].Locator != "file:"+hash {
		t.Fatalf("root: %#v", units[0])
	}
	if units[1].Anchor != "appendix-sample/doan-2" || units[1].Text != "é A B" || units[1].Label != "Đoạn 2" || units[1].ParentID != units[0].ID || units[1].Locator != "file:"+hash+":block:2" {
		t.Fatalf("paragraph: %#v", units[1])
	}
	if units[2].Anchor != "appendix-sample/bang-1/hang-2" || units[2].Text != "a|b\n | \nc" || !reflect.DeepEqual(units[2].Cells, []string{"a|b\n", "\nc"}) || units[2].Label != "Bảng 1, hàng 2" || units[2].ParentID != units[0].ID || units[2].Locator != "file:"+hash+":table:1:row:2" {
		t.Fatalf("row: %#v", units[2])
	}
}

func TestReadAppendixRejectsDigestMismatch(t *testing.T) {
	b := makeZIP(t, validMembers())
	got, err := ReadAppendix(context.Background(), bytes.NewReader(b), int64(len(b)), "sample", "title", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err == nil || got != nil {
		t.Fatalf("got %#v, %v", got, err)
	}
}

func TestReadAppendixInputFailures(t *testing.T) {
	b := makeZIP(t, validMembers())
	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		size int64
	}{
		{"cancelled", ctx, int64(len(b))},
		{"truncated", context.Background(), int64(len(b) + 1)},
		{"oversized", context.Background(), maxFileBytes + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadAppendix(tc.ctx, bytes.NewReader(b), tc.size, "sample", "title", hash)
			if err == nil || got != nil {
				t.Fatalf("got %#v, %v", got, err)
			}
		})
	}
}

func TestReadAppendixNoPartialOnFailure(t *testing.T) {
	m := validMembers()
	m[2].text = string(document(`<w:p><w:r><w:t>good</w:t></w:r></w:p><w:p><w:ins/></w:p>`))
	b := makeZIP(t, m)
	got, err := ReadAppendix(context.Background(), bytes.NewReader(b), int64(len(b)), "sample", "title", fmt.Sprintf("%x", sha256.Sum256(b)))
	if err == nil || got != nil {
		t.Fatalf("got %#v, %v", got, err)
	}
}

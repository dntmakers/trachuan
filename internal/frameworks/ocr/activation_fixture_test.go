package ocr

import (
	"bytes"
	"encoding/binary"
	"image/jpeg"
	"os"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func TestActivationFixture_Text(t *testing.T) {
	for _, tc := range []struct {
		name     string
		min, max int
	}{
		{"activation-vi-sample.txt", 6000, 10000},
		{"activation-vi-smallprint.txt", 1, 10000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.name)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) < tc.min || len(data) > tc.max || !utf8.Valid(data) || !norm.NFC.IsNormal(data) || bytes.Contains(data, []byte("\r")) || !bytes.HasSuffix(data, []byte("\n")) {
				t.Fatalf("invalid text fixture: %d bytes", len(data))
			}
			if tc.name == "activation-vi-sample.txt" {
				seen := make(map[string]bool)
				for _, line := range bytes.Split(data, []byte("\n")) {
					if utf8.RuneCount(line) >= 20 && seen[string(line)] {
						t.Fatalf("repeated sample line: %s", line)
					}
					seen[string(line)] = true
				}
				if bytes.HasSuffix(data, []byte("\n\n")) {
					t.Fatal("sample has trailing blank line")
				}
			}
			if tc.name == "activation-vi-smallprint.txt" && (bytes.Count(data, []byte("\n")) < 15 || bytes.Count(data, []byte("\n")) > 25) {
				t.Fatal("small print must have 15 to 25 lines")
			}
		})
	}
}

func TestActivationFixture_JPEG(t *testing.T) {
	data, err := os.ReadFile("testdata/activation-vi-smallprint.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 7000000 {
		t.Fatalf("JPEG is %d bytes", len(data))
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 1654 || img.Bounds().Dy() != 2339 {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		t.Fatal("missing JPEG start")
	}
	for pos := 2; pos+4 <= len(data); {
		if data[pos] != 0xff {
			t.Fatal("invalid JPEG marker")
		}
		marker := data[pos+1]
		if marker == 0xc0 {
			return
		}
		if marker == 0xda || marker == 0xd9 {
			break
		}
		length := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if length < 2 || pos+2+length > len(data) {
			t.Fatal("invalid JPEG segment")
		}
		pos += 2 + length
	}
	t.Fatal("JPEG does not have a baseline frame")
}

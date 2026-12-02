package lawinput

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func sampleProjection() Projection {
	return Projection{
		Version: ProjectionVersion,
		Targets: []ProjectedTarget{
			{
				DocumentKey: "vn:vbpl:1",
				Anchor:      "dieu-5",
				Document: ProjectedDocument{
					Present:          true,
					NumberNorm:       "09/2020/TT-NHNN",
					TextSource:       "source_tree",
					TextComplete:     true,
					BaselineServed:   false,
					StatusClass:      "in_force",
					StatusBasis:      "source_status",
					IsCurrent:        true,
					ValidityConflict: false,
					EffectiveFrom:    strPtr("2021-01-01"),
					EffectiveTo:      nil,
				},
				Present: true,
				Text:    "Điều 5. Quy định <chung> & \"nháy\"\n1. Khoản một.",
				Heading: "Quy định chung",
				Ancestors: []ProjectedAncestor{
					{Anchor: "chuong-1", Heading: "Chương I", Ambiguous: false},
				},
				AnchorAmbiguous:  false,
				OwnText:          "Điều 5. Quy định <chung> & \"nháy\"",
				OwnTextAmbiguous: false,
			},
			{
				DocumentKey: "vn:vbpl:1",
				Anchor:      "dieu-99",
				Document: ProjectedDocument{
					Present:          true,
					NumberNorm:       "09/2020/TT-NHNN",
					TextSource:       "source_tree",
					TextComplete:     true,
					BaselineServed:   false,
					StatusClass:      "in_force",
					StatusBasis:      "source_status",
					IsCurrent:        true,
					ValidityConflict: false,
					EffectiveFrom:    strPtr("2021-01-01"),
					EffectiveTo:      nil,
				},
				Present:   false,
				Ancestors: []ProjectedAncestor{},
			},
			{
				DocumentKey: "vn:vbpl:2",
				Anchor:      "dieu-1",
				Document:    ProjectedDocument{Present: false},
				Present:     false,
				Ancestors:   []ProjectedAncestor{},
			},
		},
	}
}

func TestProjection_RoundTripAndCanonical(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Projection
	}{
		{"empty", Projection{Version: ProjectionVersion, Targets: []ProjectedTarget{}}},
		{"populated", sampleProjection()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteProjection(&buf, tc.in); err != nil {
				t.Fatalf("WriteProjection: %v", err)
			}
			got, err := ReadProjection(bytes.NewReader(buf.Bytes()))
			if err != nil {
				t.Fatalf("ReadProjection: %v", err)
			}
			if !reflect.DeepEqual(got, tc.in) {
				t.Fatalf("round-trip mismatch:\ngot  %+v\nwant %+v", got, tc.in)
			}
			again, err := MarshalProjection(got)
			if err != nil {
				t.Fatalf("MarshalProjection: %v", err)
			}
			if !bytes.Equal(again, buf.Bytes()) {
				t.Fatal("re-encoded bytes differ")
			}
		})
	}
}

func TestProjection_StrictReaderRefusesMutations(t *testing.T) {
	valid, err := MarshalProjection(sampleProjection())
	if err != nil {
		t.Fatalf("MarshalProjection: %v", err)
	}
	emptyValid, err := MarshalProjection(Projection{Version: ProjectionVersion, Targets: []ProjectedTarget{}})
	if err != nil {
		t.Fatalf("MarshalProjection(empty): %v", err)
	}

	cases := []struct {
		name string
		raw  []byte
	}{
		{"empty-bytes", nil},
		{"trailing-newline", append(bytes.Clone(emptyValid), '\n')},
		{"whitespace", []byte(`{"targets": [], "version": 1}`)},
		{"wrong-key-order", []byte(`{"version":1,"targets":[]}`)},
		{"unknown-top-field", []byte(`{"extra":1,"targets":[],"version":1}`)},
		{"duplicate-key", []byte(`{"targets":[],"version":1,"version":1}`)},
		{"wrong-case-key", []byte(`{"Targets":[],"version":1}`)},
		{"missing-targets", []byte(`{"version":1}`)},
		{"null-targets", []byte(`{"targets":null,"version":1}`)},
		{"wrong-version", []byte(`{"targets":[],"version":2}`)},
		{"float-version", []byte(`{"targets":[],"version":1.0}`)},
		{"html-escaped-angle", bytes.Replace(valid, []byte("<chung>"), []byte(`\u003cchung\u003e`), 1)},
		{"trailing-garbage", append(bytes.Clone(emptyValid), []byte(`{}`)...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, parseErr := ParseProjection(tc.raw); parseErr == nil {
				t.Fatalf("ParseProjection(%s) accepted invalid bytes", tc.name)
			}
		})
	}
}

func TestProjection_ValidationRules(t *testing.T) {
	t.Run("unsorted-targets", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0], p.Targets[2] = p.Targets[2], p.Targets[0]
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted unsorted targets")
		}
	})

	t.Run("duplicate-target", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[1] = p.Targets[0]
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted duplicate target")
		}
	})

	t.Run("inconsistent-document", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[1].Document.NumberNorm = "different"
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted inconsistent document metadata for same document_key")
		}
	})

	t.Run("absent-document-with-present-target", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[2].Present = true
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted present target in absent document")
		}
	})

	t.Run("absent-target-with-text", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[1].OwnText = "stray"
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted text on absent target")
		}
	})

	t.Run("absent-document-with-fields", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[2].Document.NumberNorm = "stray"
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted metadata on absent document")
		}
	})

	t.Run("invalid-document-key", func(t *testing.T) {
		p := Projection{Version: ProjectionVersion, Targets: []ProjectedTarget{{DocumentKey: "us:1", Anchor: "dieu-1", Ancestors: []ProjectedAncestor{}}}}
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted invalid document key")
		}
	})

	t.Run("invalid-effective-range", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Document.EffectiveTo = strPtr("2020-01-01")
		p.Targets[1].Document.EffectiveTo = strPtr("2020-01-01")
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted eff_to before eff_from")
		}
	})

	t.Run("invalid-utf8", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Text = string([]byte{0xff, 0xfe})
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("accepted invalid UTF-8")
		}
	})

	t.Run("size-bound", func(t *testing.T) {
		huge := bytes.NewReader(bytes.Repeat([]byte("a"), MaxProjectionBytes+1))
		if _, err := ReadProjection(huge); err == nil {
			t.Fatal("accepted oversized projection stream")
		}
		p := sampleProjection()
		p.Targets[0].Text = strings.Repeat("x", MaxProjectionBytes)
		if _, err := MarshalProjection(p); err == nil {
			t.Fatal("marshaled oversized projection")
		}
	})
}

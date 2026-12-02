package lawinput

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releasechanges"
)

func strPtr(s string) *string { return &s }

func canonicalRaw(t *testing.T, p Projection) []byte {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	canon, err := releasechanges.CanonicalPayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(canon)
}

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
				TargetAmbiguous:  false,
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

	t.Run("out-of-order-ancestors-slash-prefix", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Anchor = "dieu-5/khoan-2/diem-a"
		p.Targets[0].Ancestors = []ProjectedAncestor{
			{Anchor: "dieu-5/khoan-2", Heading: "K2"},
			{Anchor: "dieu-5", Heading: "D5"},
		}
		if _, err := ParseProjection(canonicalRaw(t, p)); err == nil {
			t.Fatal("accepted out-of-order slash-prefixed ancestor chain")
		}
	})

	t.Run("unusual-valid-nesting-accepted", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Anchor = "dieu-5/khoan-2"
		p.Targets[0].Ancestors = []ProjectedAncestor{
			{Anchor: "chuong-1", Heading: "Chương I"},
			{Anchor: "chuong-1/muc-1", Heading: "Mục 1"},
			{Anchor: "tieu-muc-1", Heading: "Tiểu mục 1"},
			{Anchor: "dieu-5", Heading: "Điều 5"},
		}
		raw, marshalErr := MarshalProjection(p)
		if marshalErr != nil {
			t.Fatalf("MarshalProjection(tieu-muc chain): %v", marshalErr)
		}
		if _, parseErr := ParseProjection(raw); parseErr != nil {
			t.Fatalf("ParseProjection(tieu-muc chain): %v", parseErr)
		}

		p2 := sampleProjection()
		p2.Targets[0].Anchor = "chuong-1"
		p2.Targets[0].Ancestors = []ProjectedAncestor{
			{Anchor: "dieu-1", Heading: "Attached"},
		}
		raw2, marshalErr := MarshalProjection(p2)
		if marshalErr != nil {
			t.Fatalf("MarshalProjection(dieu->chuong): %v", marshalErr)
		}
		if _, parseErr := ParseProjection(raw2); parseErr != nil {
			t.Fatalf("ParseProjection(dieu->chuong): %v", parseErr)
		}
	})

	t.Run("duplicate-ancestor-anchor", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Ancestors = []ProjectedAncestor{
			{Anchor: "chuong-1", Heading: "C1"},
			{Anchor: "chuong-1", Heading: "C1"},
		}
		if _, err := ParseProjection(canonicalRaw(t, p)); err == nil {
			t.Fatal("accepted duplicate ancestor anchor")
		}
	})

	t.Run("ancestor-equals-target", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Ancestors = []ProjectedAncestor{
			{Anchor: "dieu-5", Heading: "D5"},
		}
		if _, err := ParseProjection(canonicalRaw(t, p)); err == nil {
			t.Fatal("accepted target anchor repeated in ancestors")
		}
	})

	t.Run("contradictory-ambiguity-summary-false-with-ambiguous-ancestor", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Ancestors[0].Ambiguous = true
		p.Targets[0].AnchorAmbiguous = false
		if _, err := ParseProjection(canonicalRaw(t, p)); err == nil {
			t.Fatal("accepted anchor_ambiguous=false with ambiguous ancestor")
		}
	})

	t.Run("contradictory-ambiguity-summary-true-with-no-ambiguous-level", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].TargetAmbiguous = false
		p.Targets[0].Ancestors[0].Ambiguous = false
		p.Targets[0].AnchorAmbiguous = true
		if _, err := ParseProjection(canonicalRaw(t, p)); err == nil {
			t.Fatal("accepted anchor_ambiguous=true with no ambiguous level")
		}
	})

	t.Run("contradictory-ambiguity-suffixed-anchor-false", func(t *testing.T) {
		p := sampleProjection()
		p.Targets[0].Anchor = "dieu-5~2"
		p.Targets[0].TargetAmbiguous = false
		p.Targets[0].AnchorAmbiguous = false
		if _, err := ParseProjection(canonicalRaw(t, p)); err == nil {
			t.Fatal("accepted suffixed target anchor with target_ambiguous=false")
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

func TestValidateProjection_MatchesMarshalRules(t *testing.T) {
	if err := ValidateProjection(sampleProjection()); err != nil {
		t.Fatalf("ValidateProjection(valid): %v", err)
	}
	emptyTextSource := sampleProjection()
	emptyTextSource.Targets[0].Document.TextSource = ""
	emptyTextSource.Targets[1].Document.TextSource = ""
	if err := ValidateProjection(emptyTextSource); err == nil {
		t.Fatal("accepted present document with empty text_source")
	}
}

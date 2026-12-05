package releasechanges

import (
	"bytes"
	"io"
	"reflect"
	"testing"
)

func TestDigest_Fields(t *testing.T) {
	key, other := "key", "other"
	header := Header{Version: Version, Country: "vn", Release: "r"}
	rows := []Row{{Ordinal: 1, Kind: "document_added", Key: &key, Payload: `{"key":"key"}`}}
	original, err := Digest(header, rows)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := Digest(header, rows)
	if err != nil || repeated != original {
		t.Fatalf("unstable %s %v", repeated, err)
	}
	for _, row := range []Row{{Ordinal: 1, Kind: "document_removed", Key: &key, Payload: rows[0].Payload}, {Ordinal: 1, Kind: rows[0].Kind, Key: &other, Payload: rows[0].Payload}, {Ordinal: 1, Kind: rows[0].Kind, Key: &key, Key2: &other, Payload: rows[0].Payload}, {Ordinal: 1, Kind: rows[0].Kind, Key: &key, Payload: `{}`}} {
		got, digestErr := Digest(header, []Row{row})
		if digestErr != nil || got == original {
			t.Fatalf("unchanged %v %v", row, digestErr)
		}
	}
	if _, versionErr := NewHasher(Header{Version: 1, Country: "vn", Release: "r"}); versionErr == nil {
		t.Fatal("unknown version")
	}
	predecessor := "p"
	identity := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, h := range []Header{{Version: Version, Country: "other", Release: "r"}, {Version: Version, Country: "vn", Release: "other"}, {Version: Version, Country: "vn", Release: "r", Predecessor: &predecessor}, {Version: Version, Country: "vn", Release: "r", PredecessorIdentityHash: &identity}} {
		got, digestErr := Digest(h, rows)
		if digestErr != nil || got == original {
			t.Fatalf("header unchanged %v %v", h, digestErr)
		}
	}
	baseline, err := Digest(Header{Version: Version, Country: "vn", Release: "r", Baseline: true}, nil)
	if err != nil || baseline == original {
		t.Fatal(baseline, err)
	}
	h, err := NewHasher(header)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Add(rows[0]); err != nil {
		t.Fatal(err)
	}
	if h.Counts()["document_added"] != 1 || h.Counts()["document_removed"] != 0 {
		t.Fatal(h.Counts())
	}
}

func TestKindsForVersion(t *testing.T) {
	const v2 = "document_added,document_removed,document_validity,provision_text,document_key"
	for _, tc := range []struct {
		version int
		columns string
	}{{2, v2}, {3, v2 + ",provision_validity"}} {
		got, err := CountColumnsForVersion(tc.version)
		if err != nil || got != tc.columns {
			t.Fatalf("version %d: columns %q, error %v", tc.version, got, err)
		}
		versionKinds, kindsErr := KindsForVersion(tc.version)
		if kindsErr != nil {
			t.Fatal(kindsErr)
		}
		versionKinds[0] = "changed"
		again, kindsErr := CountColumnsForVersion(tc.version)
		if kindsErr != nil || again != tc.columns {
			t.Fatalf("mutated version %d: %q, %v", tc.version, again, kindsErr)
		}
	}
	if Version != 2 || CountColumns() != v2 || KindCount != 5 {
		t.Fatalf("changed defaults: %d %s %d", Version, CountColumns(), KindCount)
	}
	for _, version := range []int{-1, 0, 1, 4} {
		if _, err := KindsForVersion(version); err == nil {
			t.Fatalf("accepted kinds version %d", version)
		}
		if _, err := CountColumnsForVersion(version); err == nil {
			t.Fatalf("accepted columns version %d", version)
		}
	}
}

func TestHasher_VersionThree(t *testing.T) {
	var output bytes.Buffer
	h, err := NewWriterForVersion(3, Header{Version: 3, Country: "vn", Release: "r"}, &output)
	if err != nil {
		t.Fatal(err)
	}
	key := "vn:key"
	if err = h.Add(Row{Ordinal: 1, Kind: "provision_validity", Key: &key, Payload: `{}`}); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "v3\tvn\tr\t\t\t0\n1\tprovision_validity\tvn:key\t\t{}\n"; got != want {
		t.Fatalf("bytes %q, want %q", got, want)
	}
	if got, want := h.Sum(), "ec1b391d8e95c7ae8d366de484ad94b6645430414067b94b4fe28a87b2250b63"; got != want {
		t.Fatalf("digest %s, want %s", got, want)
	}
	want := map[string]int{"document_added": 0, "document_removed": 0, "document_validity": 0, "provision_text": 0, "document_key": 0, "provision_validity": 1}
	if got := h.Counts(); !reflect.DeepEqual(got, want) {
		t.Fatalf("counts %v, want %v", got, want)
	}
}

func TestVersionedConstructors_ValidateVersion(t *testing.T) {
	for _, version := range []int{0, 1, 4} {
		header := Header{Version: version, Country: "vn", Release: "r"}
		if _, err := NewHasherForVersion(version, header); err == nil {
			t.Errorf("hasher accepted version %d", version)
		}
		if _, err := NewWriterForVersion(version, header, io.Discard); err == nil {
			t.Errorf("writer accepted version %d", version)
		}
	}
	header := Header{Version: 3, Country: "vn", Release: "r"}
	if _, err := NewHasherForVersion(2, header); err == nil {
		t.Error("hasher accepted mismatched version")
	}
	if _, err := NewWriterForVersion(2, header, io.Discard); err == nil {
		t.Error("writer accepted mismatched version")
	}
	h, err := NewHasherForVersion(3, header)
	if err != nil {
		t.Fatal(err)
	}
	key := "vn:key"
	if err = h.Add(Row{Ordinal: 1, Kind: "provision_validity", Key: &key, Payload: `{}`}); err != nil {
		t.Fatal(err)
	}
	if got, want := h.Sum(), "ec1b391d8e95c7ae8d366de484ad94b6645430414067b94b4fe28a87b2250b63"; got != want {
		t.Fatalf("digest %s, want %s", got, want)
	}
}

func TestHasher_RefusesVersionOneAndProvisionValidity(t *testing.T) {
	for _, version := range []int{0, 1, 3, 4} {
		if _, err := NewHasher(Header{Version: version, Country: "vn", Release: "r"}); err == nil {
			t.Errorf("accepted version %d", version)
		}
		if _, err := NewWriter(Header{Version: version, Country: "vn", Release: "r"}, io.Discard); err == nil {
			t.Fatalf("writer accepted version %d", version)
		}
	}
	h, err := NewHasher(Header{Version: Version, Country: "vn", Release: "r"})
	if err != nil {
		t.Fatal(err)
	}
	key := "key"
	if h.Add(Row{Ordinal: 1, Kind: "provision_validity", Key: &key, Payload: `{}`}) == nil {
		t.Fatal("accepted provision_validity")
	}
	if _, ok := h.Counts()["provision_validity"]; ok || len(h.Counts()) != KindCount {
		t.Fatalf("counts %v", h.Counts())
	}
}

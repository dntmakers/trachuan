package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"slices"
	"testing"
)

func toZIP64(b []byte, plain func([]byte), edit func(record, locator []byte)) []byte {
	e := endRecord(b)
	records := uint64(binary.LittleEndian.Uint16(b[e+10:]))
	record := make([]byte, 56)
	binary.LittleEndian.PutUint32(record, 0x06064b50)
	binary.LittleEndian.PutUint64(record[4:], 44)
	binary.LittleEndian.PutUint16(record[12:], 45)
	binary.LittleEndian.PutUint16(record[14:], 45)
	binary.LittleEndian.PutUint64(record[24:], records)
	binary.LittleEndian.PutUint64(record[32:], records)
	binary.LittleEndian.PutUint64(record[40:], uint64(binary.LittleEndian.Uint32(b[e+12:])))
	binary.LittleEndian.PutUint64(record[48:], uint64(binary.LittleEndian.Uint32(b[e+16:])))
	locator := make([]byte, 20)
	binary.LittleEndian.PutUint32(locator, 0x07064b50)
	binary.LittleEndian.PutUint64(locator[8:], uint64(e))
	binary.LittleEndian.PutUint32(locator[16:], 1)
	if edit != nil {
		edit(record, locator)
	}
	out := slices.Concat(b[:e], record, locator, b[e:])
	plain(out)
	return out
}

func allSentinels(b []byte) {
	countSentinel(b)
	setEnd32(b, 12, 0xffffffff)
	setEnd32(b, 16, 0xffffffff)
}

func countSentinel(b []byte) {
	setEnd16(b, 8, 0xffff)
	setEnd16(b, 10, 0xffff)
}

func noSentinels([]byte) {}

func setRecord64(field int, v uint64) func(record, locator []byte) {
	return func(record, _ []byte) { binary.LittleEndian.PutUint64(record[field:], v) }
}

func TestPackageZIP64(t *testing.T) {
	plainSize := directoryBytes(makeZIP(t, validMembers()))
	tests := []struct {
		name    string
		members []member
		plain   func([]byte)
		edit    func(record, locator []byte)
		valid   bool
		bounded bool
	}{
		{"all sentinels", validMembers(), allSentinels, nil, true, false},
		{"count sentinel only", validMembers(), countSentinel, nil, true, false},
		{"record without sentinels", validMembers(), noSentinels, nil, true, false},
		{"members over cap", withExtras(5000), allSentinels, nil, false, true},
		{"declared count below directory", withExtras(5000), allSentinels, func(r, l []byte) {
			setRecord64(24, 3)(r, l)
			setRecord64(32, 3)(r, l)
		}, false, true},
		{"huge member count", validMembers(), allSentinels, setRecord64(32, 1<<62), false, false},
		{"directory offset inconsistent", validMembers(), allSentinels, func(r, _ []byte) { r[48]++ }, false, false},
		{"directory offset huge", validMembers(), allSentinels, setRecord64(48, 1<<63), false, false},
		{"directory size inconsistent", validMembers(), allSentinels, setRecord64(40, uint64(plainSize-1)), false, false},
		{"directory size huge", validMembers(), allSentinels, setRecord64(40, 1<<63), false, false},
		{"plain size disagrees with record", validMembers(), countSentinel, setRecord64(40, uint64(plainSize-1)), false, false},
		{"plain count disagrees with record", validMembers(), noSentinels, setRecord64(32, 2), false, false},
		{"record signature", validMembers(), allSentinels, func(r, _ []byte) { r[0] ^= 0xff }, false, false},
		{"record size", validMembers(), allSentinels, setRecord64(4, 45), false, false},
		{"record size huge", validMembers(), allSentinels, setRecord64(4, 1<<63), false, false},
		{"record not before locator", validMembers(), allSentinels, func(_, l []byte) { l[8]-- }, false, false},
		{"record offset huge", validMembers(), allSentinels, func(_, l []byte) { binary.LittleEndian.PutUint64(l[8:], 1<<63) }, false, false},
		{"locator disk", validMembers(), allSentinels, func(_, l []byte) { l[4] = 1 }, false, false},
		{"locator disk count", validMembers(), allSentinels, func(_, l []byte) { l[16] = 2 }, false, false},
		{"sentinels without locator", validMembers(), allSentinels, func(_, l []byte) { l[0] ^= 0xff }, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plain := makeZIP(t, tt.members)
			dir := directoryBytes(plain)
			b := toZIP64(plain, tt.plain, tt.edit)
			if tt.valid {
				if _, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); err != nil {
					t.Fatalf("fixture is not a ZIP64 archive: %v", err)
				}
			}
			r := &countingReader{r: bytes.NewReader(b)}
			got, err := readPackage(context.Background(), r, int64(len(b)))
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v, err=%v", tt.valid, err)
			}
			if tt.valid && string(got) != validMembers()[2].text {
				t.Fatal("wrong selected document")
			}
			if tt.bounded && r.read >= dir {
				t.Fatalf("read %d bytes for a %d-byte central directory", r.read, dir)
			}
		})
	}
}

func TestPackageZIP32LocatorLikeComment(t *testing.T) {
	tests := []struct {
		name    string
		locator []byte
	}{
		{"zero fields", append([]byte("PK\x06\x07"), make([]byte, 16)...)},
		{"single disk fields", binary.LittleEndian.AppendUint32(append([]byte("PK\x06\x07"), make([]byte, 12)...), 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := makeZIP(t, validMembers(), rawMember{header: zip.FileHeader{Name: "media/note.bin", Method: zip.Store, Comment: "note " + string(tt.locator)}})
			if !bytes.Equal(b[endRecord(b)-20:endRecord(b)], tt.locator) {
				t.Fatal("comment does not end at the end record")
			}
			if _, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); err != nil {
				t.Fatalf("fixture is not a ZIP archive: %v", err)
			}
			if _, err := admit(context.Background(), b); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPackageZIP64PrependedData(t *testing.T) {
	b := append(make([]byte, 16), toZIP64(makeZIP(t, validMembers()), allSentinels, nil)...)
	if _, err := admit(context.Background(), b); err == nil {
		t.Fatal("accepted ZIP64 package with prepended data")
	}
}

package releaseverify

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func rawHeader(t *testing.T, typeflag byte, name string, size int64) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := tar.NewWriter(&out).WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0644, Size: size, Format: tar.FormatUSTAR}); err != nil {
		t.Fatal(err)
	}
	block := bytes.Clone(out.Bytes()[:512])
	block[156] = typeflag
	copy(block[148:156], "        ")
	sum := 0
	for _, b := range block {
		sum += int(b)
	}
	copy(block[148:156], fmt.Sprintf("%06o\x00 ", sum))
	return block
}

func rawEntry(t *testing.T, typeflag byte, name string, data []byte) []byte {
	t.Helper()
	padding := (512 - len(data)%512) % 512
	return append(append(rawHeader(t, typeflag, name, int64(len(data))), data...), make([]byte, padding)...)
}

func paxRecord(key string, length int) []byte {
	prefix := strconv.Itoa(length) + " " + key + "="
	return []byte(prefix + strings.Repeat("a", length-len(prefix)-1) + "\n")
}

func gzipped(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func endOfArchive() []byte { return make([]byte, 1024) }

func TestHostBundle_StreamCapIsComputedFromRules(t *testing.T) {
	limits := map[string]int64{"content and framing": 64*1024*1024 + 8192*(512+512) + 2*512, "bytes": 75498496}
	for name, want := range limits {
		if hostBundleStream != want {
			t.Fatalf("stream cap %d, %s %d", hostBundleStream, name, want)
		}
	}
}

func TestHostBundle_BoundsDecompressedStream(t *testing.T) {
	const chain = 80
	member := rawEntry(t, tar.TypeReg, "deploy/host/x", []byte("x"))
	build := func(meta func() []byte) []byte {
		var out []byte
		for range chain {
			out = append(out, meta()...)
		}
		return append(append(out, member...), endOfArchive()...)
	}
	cases := map[string][]byte{
		"pax header chain": build(func() []byte { return rawEntry(t, tar.TypeXHeader, "pax", paxRecord("comment", 1<<20)) }),
		"long name chain": build(func() []byte {
			return rawEntry(t, tar.TypeGNULongName, "././@LongLink", append([]byte("deploy/host/"), bytes.Repeat([]byte("a"), 1<<20-12)...))
		}),
		"global header stream": build(func() []byte {
			return rawEntry(t, tar.TypeXGlobalHeader, "pax_global_header", paxRecord("comment", 1<<20))
		}),
	}
	for name, stream := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := hostBundleArchive(gzipped(t, stream)); !errors.Is(err, errHostBundleStream) {
				t.Fatalf("got %v, want the stream cap", err)
			}
		})
	}
}

func TestHostBundle_CountsEveryDecompressedByte(t *testing.T) {
	stream := append(append(rawEntry(t, tar.TypeXGlobalHeader, "pax_global_header", paxRecord("comment", 52)), rawEntry(t, tar.TypeDir, "deploy", nil)...), endOfArchive()...)
	data := gzipped(t, stream)
	if _, err := readHostArchive(data, int64(len(stream))); err != nil {
		t.Fatalf("refused a stream at its cap: %v", err)
	}
	if _, err := readHostArchive(data, int64(len(stream))-1); !errors.Is(err, errHostBundleStream) {
		t.Fatalf("got %v, want the stream cap", err)
	}
}

func TestHostBundle_LargestAllowedArchiveFitsStreamCap(t *testing.T) {
	global := bundleEntry{header: tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": strings.Repeat("a", 40)}}}
	entries := append([]bundleEntry{global}, baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/large", Mode: 0644}, zeros: 64*1024*1024 - 12 - 8187})...)
	for i := range 8187 {
		entries = append(entries, bundleFile(fmt.Sprintf("deploy/host/f%d", i), []byte("x")))
	}
	if len(entries) != 8192 {
		t.Fatalf("built %d entries", len(entries))
	}
	if _, err := hostBundleArchive(hostArchive(t, entries...)); err != nil {
		t.Fatalf("refused the largest archive the rules allow: %v", err)
	}
}

func TestHostBundle_ReadsLikeTheHostAroundTheArchive(t *testing.T) {
	descriptor := []byte(`{"version":1,"baselines":{},"enable":[]}`)
	tarStream := append(append(rawEntry(t, tar.TypeDir, "deploy", nil), rawEntry(t, tar.TypeDir, "deploy/host", nil)...), rawEntry(t, tar.TypeReg, "deploy/host/workshop-contracts.json", descriptor)...)
	complete := append(bytes.Clone(tarStream), endOfArchive()...)
	bomb := gzipped(t, make([]byte, 128*1024*1024))
	understated := append(rawHeader(t, tar.TypeReg, "deploy/host/x", 10), bytes.Repeat([]byte("g"), 1024)...)
	for _, tc := range []struct {
		name   string
		data   []byte
		accept bool
	}{
		{"archive split across gzip members", append(gzipped(t, complete[:700]), gzipped(t, complete[700:])...), true},
		{"gzip member after the end marker", append(gzipped(t, complete), bomb...), true},
		{"data after the end marker", gzipped(t, append(bytes.Clone(complete), make([]byte, 128*1024*1024)...)), true},
		{"garbage after the end marker", gzipped(t, append(bytes.Clone(complete), bytes.Repeat([]byte("g"), 4096)...)), true},
		{"size understates trailing garbage", gzipped(t, append(append(bytes.Clone(tarStream), understated...), endOfArchive()...)), false},
		{"no end marker", gzipped(t, tarStream), true},
		{"single zero block then garbage", gzipped(t, append(append(bytes.Clone(tarStream), make([]byte, 512)...), bytes.Repeat([]byte("g"), 512)...)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := hostBundleArchive(tc.data)
			if (err == nil) != tc.accept || errors.Is(err, errHostBundleStream) {
				t.Fatalf("accept=%v: %v", err == nil, err)
			}
			if tc.accept && (!got.present || !bytes.Equal(got.descriptor, descriptor)) {
				t.Fatal("wrong descriptor")
			}
		})
	}
}

package releaseverify

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
)

type bundleEntry struct {
	header    tar.Header
	data      []byte
	zeros     int64
	unwritten bool
}

func bundleDir(name string) bundleEntry {
	return bundleEntry{header: tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0755}}
}

func bundleFile(name string, data []byte) bundleEntry {
	return bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0644, Size: int64(len(data))}, data: data}
}

func hostArchive(t *testing.T, entries ...bundleEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	truncated := false
	for _, entry := range entries {
		h := entry.header
		if entry.zeros > 0 {
			h.Size = entry.zeros
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if entry.unwritten {
			truncated = true
			break
		}
		if _, err := w.Write(entry.data); err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(w, zeroReader{}, entry.zeros); err != nil {
			t.Fatal(err)
		}
	}
	if !truncated {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func baseEntries(extra ...bundleEntry) []bundleEntry {
	return append([]bundleEntry{bundleDir("deploy/"), bundleDir("deploy/host/"), bundleFile("deploy/host/install.sh", []byte("#!/bin/bash\n"))}, extra...)
}

func TestHostBundle_ReadsDescriptorUnderBundleRules(t *testing.T) {
	descriptor := []byte(`{"version":1,"baselines":{},"enable":[]}`)
	global := bundleEntry{header: tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": strings.Repeat("a", 40)}}}
	for _, tc := range []struct {
		name    string
		entries []bundleEntry
		present bool
	}{
		{"descriptor", baseEntries(bundleFile("deploy/host/workshop-contracts.json", descriptor)), true},
		{"git archive header", append([]bundleEntry{global}, baseEntries(bundleFile("deploy/host/workshop-contracts.json", descriptor))...), true},
		{"missing descriptor", baseEntries(), false},
		{"descriptor directory", baseEntries(bundleDir("deploy/host/workshop-contracts.json/")), false},
		{"nested file with same name", baseEntries(bundleFile("deploy/host/sub/workshop-contracts.json", descriptor)), false},
		{"descriptor at limit", baseEntries(bundleFile("deploy/host/workshop-contracts.json", bytes.Repeat([]byte(" "), 16*1024))), true},
		{"policy at limit", baseEntries(bundleFile("deploy/host/deploy-policy.json", bytes.Repeat([]byte(" "), 1024*1024))), false},
		{"expanded size at limit", baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/large", Mode: 0644}, zeros: 64*1024*1024 - 12}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := hostBundleArchive(hostArchive(t, tc.entries...))
			if err != nil || got.present != tc.present {
				t.Fatalf("present %v: %v", got.present, err)
			}
			if tc.present && tc.name == "descriptor" && !bytes.Equal(got.descriptor, descriptor) {
				t.Fatal("wrong descriptor bytes")
			}
		})
	}
}

func TestHostBundle_RefusesUnsafeEntries(t *testing.T) {
	member := func(kind byte, name, link string) bundleEntry {
		return bundleEntry{header: tar.Header{Typeflag: kind, Name: name, Linkname: link, Mode: 0644}}
	}
	cases := map[string][]bundleEntry{
		"absolute path":        baseEntries(bundleFile("/deploy/host/x", nil)),
		"absolute directory":   {bundleDir("/deploy/"), bundleDir("deploy/host/")},
		"parent component":     baseEntries(bundleFile("deploy/host/../host/x", nil)),
		"parent escape":        baseEntries(bundleFile("deploy/host/x/../../../escape", nil)),
		"dot component":        baseEntries(bundleFile("deploy/./host/x", nil)),
		"empty component":      baseEntries(bundleFile("deploy//host/x", nil)),
		"outside deploy":       baseEntries(bundleFile("other/x", nil)),
		"outside host":         baseEntries(bundleFile("deploy/x", nil)),
		"host prefix":          baseEntries(bundleFile("deploy/hostile/x", nil)),
		"host as file":         {bundleDir("deploy/"), bundleFile("deploy/host", nil)},
		"deploy as file":       {bundleFile("deploy", nil)},
		"symlink":              baseEntries(member(tar.TypeSymlink, "deploy/host/link", "/etc/passwd")),
		"hardlink":             baseEntries(member(tar.TypeLink, "deploy/host/hard", "deploy/host/install.sh")),
		"character device":     baseEntries(member(tar.TypeChar, "deploy/host/char", "")),
		"block device":         baseEntries(member(tar.TypeBlock, "deploy/host/block", "")),
		"fifo":                 baseEntries(member(tar.TypeFifo, "deploy/host/fifo", "")),
		"contiguous file":      baseEntries(member(tar.TypeCont, "deploy/host/cont", "")),
		"duplicate file":       baseEntries(bundleFile("deploy/host/install.sh", nil)),
		"duplicate directory":  baseEntries(bundleDir("deploy/host/")),
		"file and directory":   baseEntries(bundleDir("deploy/host/install.sh/")),
		"duplicate descriptor": baseEntries(bundleFile("deploy/host/workshop-contracts.json", []byte("{}")), bundleFile("deploy/host/workshop-contracts.json", []byte("{}"))),
		"oversize descriptor":  baseEntries(bundleFile("deploy/host/workshop-contracts.json", bytes.Repeat([]byte(" "), 16*1024+1))),
		"oversize policy":      baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/deploy-policy.json", Mode: 0644, Size: 1024*1024 + 1}, unwritten: true}),
		"oversize contracts":   baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/release-contracts.json", Mode: 0644, Size: 16*1024 + 1}, unwritten: true}),
		"oversize member":      baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/large", Mode: 0644, Size: 64*1024*1024 + 1}, unwritten: true}),
		"oversize total":       baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/large", Mode: 0644}, zeros: 64*1024*1024 - 12}, bundleFile("deploy/host/last", []byte("x"))),
		"truncated member":     baseEntries(bundleEntry{header: tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/workshop-contracts.json", Mode: 0644, Size: 10}, unwritten: true}),
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			if got, err := hostBundleArchive(hostArchive(t, entries...)); err == nil {
				t.Fatalf("accepted unsafe archive, descriptor present %v", got.present)
			}
		})
	}
	valid := hostArchive(t, baseEntries()...)
	corrupt := bytes.Clone(valid)
	corrupt[len(corrupt)/2] ^= 0xff
	for name, data := range map[string][]byte{"not gzip": []byte("not a gzip archive"), "empty": nil, "corrupt gzip": corrupt, "truncated gzip": valid[:len(valid)/2]} {
		t.Run(name, func(t *testing.T) {
			if _, err := hostBundleArchive(data); err == nil {
				t.Fatal("accepted invalid archive")
			}
		})
	}
}

func TestHostBundle_RefusesFileWithTrailingSlash(t *testing.T) {
	if _, _, err := hostBundleMember(&tar.Header{Typeflag: tar.TypeReg, Name: "deploy/host/x/"}); err == nil {
		t.Fatal("accepted a file named as a directory")
	}
}

func TestHostBundle_BoundsEntryCount(t *testing.T) {
	entries := func(n int) []bundleEntry {
		out := []bundleEntry{bundleDir("deploy/"), bundleDir("deploy/host/")}
		for i := len(out); i < n; i++ {
			out = append(out, bundleFile(fmt.Sprintf("deploy/host/f%d", i), nil))
		}
		return out
	}
	global := bundleEntry{header: tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "x"}}}
	if _, err := hostBundleArchive(hostArchive(t, entries(8192)...)); err != nil {
		t.Fatalf("refused 8192 entries: %v", err)
	}
	for name, archive := range map[string][]bundleEntry{"members": entries(8193), "global header": append([]bundleEntry{global}, entries(8192)...)} {
		if _, err := hostBundleArchive(hostArchive(t, archive...)); err == nil {
			t.Fatalf("%s: accepted more than 8192 entries", name)
		}
	}
}

func TestHostBundle_VerifiesHashBeforeReadingMembers(t *testing.T) {
	descriptor := []byte(`{"version":1,"baselines":{},"enable":[]}`)
	valid := hostArchive(t, baseEntries(bundleFile("deploy/host/workshop-contracts.json", descriptor))...)
	unsafe := hostArchive(t, baseEntries(bundleFile("/etc/passwd", nil))...)
	digest := func(data []byte) string {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	size := func(data []byte) json.Number { return json.Number(strconv.Itoa(len(data))) }
	got, err := readHostBundle(valid, digest(valid), size(valid))
	if err != nil || !got.present || !bytes.Equal(got.descriptor, descriptor) {
		t.Fatalf("refused signed bundle: %v", err)
	}
	flipped := bytes.Clone(valid)
	flipped[len(flipped)-1] ^= 1
	for name, tc := range map[string]struct {
		data         []byte
		sha256       string
		size         json.Number
		hashRefusal  bool
		otherRefusal bool
	}{
		"flipped byte":          {flipped, digest(valid), size(valid), true, false},
		"appended byte":         {append(bytes.Clone(valid), 0), digest(valid), size(valid), true, false},
		"wrong size":            {valid, digest(valid), json.Number(strconv.Itoa(len(valid) + 1)), true, false},
		"size beyond int64":     {valid, digest(valid), json.Number("9223372036854775808"), true, false},
		"unsafe with bad hash":  {unsafe, digest(valid), size(unsafe), true, false},
		"garbage with bad hash": {[]byte("garbage"), digest(valid), json.Number("7"), true, false},
		"unsafe with its hash":  {unsafe, digest(unsafe), size(unsafe), false, true},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readHostBundle(tc.data, tc.sha256, tc.size)
			hash := err != nil && err.Error() == "host bundle size or hash mismatch"
			if hash != tc.hashRefusal || (tc.otherRefusal && (err == nil || hash)) {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

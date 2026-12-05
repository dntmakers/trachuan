package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"testing"
)

type countingReader struct {
	r    io.ReaderAt
	read int64
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.read += int64(n)
	return n, err
}

type paddedReader struct {
	pad   int64
	data  []byte
	reads int
}

func (p *paddedReader) ReadAt(b []byte, off int64) (int, error) {
	p.reads++
	n := 0
	for n < len(b) {
		pos := off + int64(n)
		switch {
		case pos < p.pad:
			k := int(min(int64(len(b)-n), p.pad-pos))
			clear(b[n : n+k])
			n += k
		case pos-p.pad < int64(len(p.data)):
			n += copy(b[n:], p.data[pos-p.pad:])
		default:
			return n, io.EOF
		}
	}
	return n, nil
}

type countdownContext struct {
	context.Context
	left int
}

func (c *countdownContext) Err() error {
	if c.left == 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

func endRecord(b []byte) int {
	return bytes.LastIndex(b, []byte("PK\x05\x06"))
}

func setEnd16(b []byte, field int, v uint16) {
	binary.LittleEndian.PutUint16(b[endRecord(b)+field:], v)
}

func setEnd32(b []byte, field int, v uint32) {
	binary.LittleEndian.PutUint32(b[endRecord(b)+field:], v)
}

func directoryBytes(b []byte) int64 {
	return int64(binary.LittleEndian.Uint32(b[endRecord(b)+12:]))
}

func withExtras(n int) []member {
	m := validMembers()
	for i := 0; i < n; i++ {
		m = append(m, member{fmt.Sprintf("extra/%d", i), ""})
	}
	return m
}

func TestPackageRejectsOversizeFile(t *testing.T) {
	b := makeZIP(t, validMembers())
	r := &paddedReader{pad: maxFileBytes + 1 - int64(len(b)), data: b}
	if _, err := readPackage(context.Background(), r, maxFileBytes+1); err == nil {
		t.Fatal("accepted oversize file")
	}
	if r.reads != 0 {
		t.Fatalf("read %d times before refusing", r.reads)
	}
}

func TestPackageAcceptsFileAtCap(t *testing.T) {
	build := func(pad int) []byte {
		data := make([]byte, pad)
		return makeZIP(t, validMembers(), rawMember{
			header: zip.FileHeader{Name: "media/pad.bin", Method: zip.Store, CRC32: crc32.ChecksumIEEE(data), CompressedSize64: uint64(pad), UncompressedSize64: uint64(pad)},
			data:   data,
		})
	}
	b := build(maxFileBytes - len(build(0)))
	if len(b) != maxFileBytes {
		t.Fatalf("built %d bytes", len(b))
	}
	if _, err := admit(context.Background(), b); err != nil {
		t.Fatal(err)
	}
}

func TestPackageDirectoryPreflight(t *testing.T) {
	tests := []struct {
		name    string
		members []member
		patch   func([]byte) []byte
		bounded bool
	}{
		{"members over cap", withExtras(5000), func(b []byte) []byte { return b }, true},
		{"declared count below directory", withExtras(5000), func(b []byte) []byte {
			setEnd16(b, 8, 3)
			setEnd16(b, 10, 3)
			return b
		}, true},
		{"declared count above directory", validMembers(), func(b []byte) []byte {
			setEnd16(b, 8, 4)
			setEnd16(b, 10, 4)
			return b
		}, false},
		{"directory size short", validMembers(), func(b []byte) []byte {
			setEnd32(b, 12, uint32(directoryBytes(b)-1))
			return b
		}, false},
		{"directory size long", validMembers(), func(b []byte) []byte {
			setEnd32(b, 12, uint32(directoryBytes(b)+1))
			return b
		}, false},
		{"prepended data", validMembers(), func(b []byte) []byte { return append(make([]byte, 16), b...) }, false},
		{"broken directory header", validMembers(), func(b []byte) []byte {
			second := bytes.Index(b, []byte("PK\x01\x02")) + 1
			second += bytes.Index(b[second:], []byte("PK\x01\x02"))
			b[second+2] ^= 0xff
			return b
		}, false},
		{"truncated end record", validMembers(), func(b []byte) []byte { return b[:len(b)-1] }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := tt.patch(makeZIP(t, tt.members))
			r := &countingReader{r: bytes.NewReader(b)}
			if _, err := readPackage(context.Background(), r, int64(len(b))); err == nil {
				t.Fatal("accepted package")
			}
			if dir := directoryBytes(b); tt.bounded && r.read >= dir {
				t.Fatalf("read %d bytes for a %d-byte central directory", r.read, dir)
			}
		})
	}
}

func TestPackageDirectoryCancellation(t *testing.T) {
	ctx := &countdownContext{Context: context.Background(), left: 100}
	_, err := admit(ctx, makeZIP(t, withExtras(maxMembers-3)))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

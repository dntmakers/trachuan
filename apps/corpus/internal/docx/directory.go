package docx

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	endRecordLen             = 22
	endRecordSearchLen       = 65 * 1024
	endRecordSignature       = 0x06054b50
	zip64LocatorLen          = 20
	zip64LocatorSignature    = 0x07064b50
	zip64RecordLen           = 56
	zip64RecordSignature     = 0x06064b50
	directoryHeaderLen       = 46
	directoryHeaderSignature = 0x02014b50
)

var errDirectory = errors.New("open package: invalid central directory")

type directoryEnd struct {
	records, size, offset uint64
}

type archiveView struct {
	r    io.ReaderAt
	end  int64
	tail [endRecordLen]byte
}

func openDirectory(ctx context.Context, r io.ReaderAt, size int64) (*archiveView, error) {
	tail := make([]byte, min(size, endRecordSearchLen))
	if err := readFullAt(r, tail, size-int64(len(tail))); err != nil {
		return nil, err
	}
	at := -1
	for i := len(tail) - endRecordLen; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:]) == endRecordSignature {
			at = i
			break
		}
	}
	if at < 0 || at+endRecordLen+int(binary.LittleEndian.Uint16(tail[at+20:])) > len(tail) {
		return nil, errDirectory
	}
	plain := directoryEnd{
		records: uint64(binary.LittleEndian.Uint16(tail[at+10:])),
		size:    uint64(binary.LittleEndian.Uint32(tail[at+12:])),
		offset:  uint64(binary.LittleEndian.Uint32(tail[at+16:])),
	}
	dir, end, err := zip64End(r, size-int64(len(tail))+int64(at), plain)
	if err != nil {
		return nil, err
	}
	if dir.records > maxMembers {
		return nil, fmt.Errorf("too many package members")
	}
	if dir.offset > uint64(end) || dir.size != uint64(end)-dir.offset {
		return nil, errDirectory
	}
	if err = walkDirectory(ctx, r, int64(dir.offset), end, int(dir.records)); err != nil {
		return nil, err
	}
	v := &archiveView{r: r, end: end}
	binary.LittleEndian.PutUint32(v.tail[0:], endRecordSignature)
	binary.LittleEndian.PutUint16(v.tail[8:], uint16(dir.records))
	binary.LittleEndian.PutUint16(v.tail[10:], uint16(dir.records))
	binary.LittleEndian.PutUint32(v.tail[12:], uint32(dir.size))
	binary.LittleEndian.PutUint32(v.tail[16:], uint32(dir.offset))
	return v, nil
}

func zip64End(r io.ReaderAt, end int64, plain directoryEnd) (directoryEnd, int64, error) {
	sentinel := plain.records == 0xffff || plain.size == 0xffffffff || plain.offset == 0xffffffff
	if !sentinel && plain.offset+plain.size == uint64(end) {
		return plain, end, nil
	}
	locator := make([]byte, zip64LocatorLen)
	if end >= zip64LocatorLen {
		if err := readFullAt(r, locator, end-zip64LocatorLen); err != nil {
			return directoryEnd{}, 0, err
		}
	}
	if binary.LittleEndian.Uint32(locator) != zip64LocatorSignature {
		return directoryEnd{}, 0, errDirectory
	}
	recordEnd := end - zip64LocatorLen
	at := binary.LittleEndian.Uint64(locator[8:])
	if binary.LittleEndian.Uint32(locator[4:]) != 0 || binary.LittleEndian.Uint32(locator[16:]) != 1 || recordEnd < zip64RecordLen || at > uint64(recordEnd-zip64RecordLen) {
		return directoryEnd{}, 0, errDirectory
	}
	record := make([]byte, zip64RecordLen)
	if err := readFullAt(r, record, int64(at)); err != nil {
		return directoryEnd{}, 0, err
	}
	if binary.LittleEndian.Uint32(record) != zip64RecordSignature || binary.LittleEndian.Uint64(record[4:]) != uint64(recordEnd)-at-12 {
		return directoryEnd{}, 0, errDirectory
	}
	dir := directoryEnd{
		records: binary.LittleEndian.Uint64(record[32:]),
		size:    binary.LittleEndian.Uint64(record[40:]),
		offset:  binary.LittleEndian.Uint64(record[48:]),
	}
	if plain.records != 0xffff && plain.records != dir.records || plain.size != 0xffffffff && plain.size != dir.size || plain.offset != 0xffffffff && plain.offset != dir.offset {
		return directoryEnd{}, 0, errDirectory
	}
	return dir, int64(at), nil
}

func walkDirectory(ctx context.Context, r io.ReaderAt, pos, end int64, records int) error {
	header := make([]byte, directoryHeaderLen)
	for count := 0; ; count++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if pos == end && count == records {
			return nil
		}
		if count == records || pos+directoryHeaderLen > end {
			return errDirectory
		}
		if err := readFullAt(r, header, pos); err != nil {
			return err
		}
		if binary.LittleEndian.Uint32(header) != directoryHeaderSignature {
			return errDirectory
		}
		pos += directoryHeaderLen + int64(binary.LittleEndian.Uint16(header[28:])) + int64(binary.LittleEndian.Uint16(header[30:])) + int64(binary.LittleEndian.Uint16(header[32:]))
	}
}

func (v *archiveView) Size() int64 {
	return v.end + endRecordLen
}

func (v *archiveView) ReadAt(b []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("open package: negative offset")
	}
	n := 0
	if off < v.end {
		n = int(min(int64(len(b)), v.end-off))
		if err := readFullAt(v.r, b[:n], off); err != nil {
			return 0, err
		}
	}
	if pos := off + int64(n); n < len(b) && pos < v.Size() {
		n += copy(b[n:], v.tail[pos-v.end:])
	}
	if n < len(b) {
		return n, io.EOF
	}
	return n, nil
}

func readFullAt(r io.ReaderAt, b []byte, off int64) error {
	n, err := r.ReadAt(b, off)
	if n == len(b) {
		return nil
	}
	if err == nil || errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return fmt.Errorf("open package: %w", err)
}

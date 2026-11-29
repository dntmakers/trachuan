package ocr

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

type measuredReader struct {
	reader  io.Reader
	maxRead int
	total   int
}

func (r *measuredReader) Read(p []byte) (int, error) {
	if len(p) > r.maxRead {
		r.maxRead = len(p)
	}
	n, err := r.reader.Read(p)
	r.total += n
	return n, err
}

func TestSealedMember_StreamReadBounded(t *testing.T) {
	data := strings.Repeat("synthetic page\n", 400000)
	reader := &measuredReader{reader: strings.NewReader(data)}
	ref := fileReference{Size: int64(len(data)), SHA256: hashLine([]byte(data))}
	err := verifyMemberStream(reader, ref, func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
		}
		return scanner.Err()
	})
	if err != nil || reader.maxRead > 65536 {
		t.Fatalf("stream read size=%d error=%v", reader.maxRead, err)
	}
}

func TestSealedMember_RejectsDigestAfterLastRow(t *testing.T) {
	data := "first\nlast\n"
	reader := &measuredReader{reader: strings.NewReader(data)}
	ref := fileReference{Size: int64(len(data)), SHA256: hashLine([]byte("first\nlost\n"))}
	rows := 0
	err := verifyMemberStream(reader, ref, func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			rows++
		}
		return scanner.Err()
	})
	if err == nil || rows != 2 || reader.total != len(data) {
		t.Fatalf("rows=%d bytes=%d error=%v", rows, reader.total, err)
	}
}

func TestSealedMember_RejectsChangeAfterConsumedPrefix(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirPath := filepath.Join(root, "ocr")
	if err = os.Mkdir(dirPath, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dirPath, "pages.jsonl")
	data := []byte("row\nnext\n")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	dir, err := releaseverify.OpenPrivateDirectory(dirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	digest := hashLine(data)
	sealed := &sealedFileReader{root: root, bound: map[string]string{"ocr/pages.jsonl": digest}}
	ref := fileReference{Size: int64(len(data)), SHA256: digest}
	err = verifySourceMember(sealed, dir, dirPath, "pages.jsonl", ref, 100, func(r io.Reader) error {
		prefix := make([]byte, 4)
		if _, e := io.ReadFull(r, prefix); e != nil {
			return e
		}
		file, e := os.OpenFile(path, os.O_WRONLY, 0)
		if e != nil {
			return e
		}
		_, e = file.WriteAt([]byte("x"), int64(len(data)-1))
		closeErr := file.Close()
		if e != nil {
			return e
		}
		return closeErr
	})
	if err == nil {
		t.Fatal("accepted changed trailing byte")
	}
}

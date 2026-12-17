//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

type Member struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

var errTooLarge = errors.New("record member too large")

func memberOf(data []byte) Member {
	sum := sha256.Sum256(data)
	return Member{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

func BindFile(ctx context.Context, work, key string) (Member, error) {
	file, err := openKey(work, key)
	if err != nil {
		return Member{}, err
	}
	defer func() { _ = file.Close() }()
	sum := sha256.New()
	size, err := io.Copy(sum, contextReader{ctx: ctx, reader: file})
	if err != nil {
		if ctx.Err() != nil {
			return Member{}, ctx.Err()
		}
		return Member{}, fail(CodeIO, err)
	}
	return Member{Size: size, SHA256: hex.EncodeToString(sum.Sum(nil))}, nil
}

func ReadBounded(work, key string, limit int64) ([]byte, Member, error) {
	file, err := openKey(work, key)
	if err != nil {
		return nil, Member{}, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, Member{}, fail(CodeIO, err)
	}
	if int64(len(data)) > limit {
		return nil, Member{}, errTooLarge
	}
	return data, memberOf(data), nil
}

func ReadMember(work, key string, expected Member, limit int64) ([]byte, error) {
	if expected.Size > limit {
		return nil, errTooLarge
	}
	data, actual, err := ReadBounded(work, key, limit)
	if err != nil {
		return nil, err
	}
	if actual != expected {
		return nil, fail(CodeInputChanged, errors.New("record member changed"))
	}
	return data, nil
}

func VerifyMember(ctx context.Context, work, key string, expected Member) error {
	actual, err := BindFile(ctx, work, key)
	if err != nil {
		return err
	}
	if actual != expected {
		return fail(CodeInputChanged, errors.New("record member changed"))
	}
	return nil
}

func openKey(work, key string) (*os.File, error) {
	if !validKey(key) {
		return nil, fail(CodeUnsafePath, errors.New("unsafe record key"))
	}
	dir, err := unix.Open(work, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, openFailure(err)
	}
	if err = checkPrivate(dir, unix.S_IFDIR); err != nil {
		_ = unix.Close(dir)
		return nil, err
	}
	parts := strings.Split(key, "/")
	for _, part := range parts[:len(parts)-1] {
		next, openErr := unix.Openat(dir, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(dir)
		if openErr != nil {
			return nil, openFailure(openErr)
		}
		if checkErr := checkPrivate(next, unix.S_IFDIR); checkErr != nil {
			_ = unix.Close(next)
			return nil, checkErr
		}
		dir = next
	}
	fd, err := unix.Openat(dir, parts[len(parts)-1], unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	_ = unix.Close(dir)
	if err != nil {
		return nil, openFailure(err)
	}
	if err = checkPrivate(fd, unix.S_IFREG); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), "proof member"), nil
}

func checkPrivate(fd int, kind uint16) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fail(CodeIO, err)
	}
	if st.Mode&unix.S_IFMT != kind || st.Uid != uint32(os.Getuid()) || st.Mode&0o7077 != 0 {
		return fail(CodeUnsafePath, errors.New("unsafe proof path"))
	}
	if kind == unix.S_IFREG && st.Nlink != 1 {
		return fail(CodeUnsafePath, errors.New("aliased proof file"))
	}
	return nil
}

func openFailure(err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EISDIR) {
		return fail(CodeUnsafePath, errors.New("unsafe proof path"))
	}
	return fail(CodeIO, err)
}

func bindExecutable(path string) (Member, error) {
	file, err := os.Open(path)
	if err != nil {
		return Member{}, fail(CodeRuntime, err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return Member{}, fail(CodeRuntime, errors.New("executable is not a regular file"))
	}
	sum := sha256.New()
	size, err := io.Copy(sum, file)
	if err != nil {
		return Member{}, fail(CodeRuntime, err)
	}
	return Member{Size: size, SHA256: hex.EncodeToString(sum.Sum(nil))}, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

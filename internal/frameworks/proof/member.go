//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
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

type MemberReader struct {
	file     *os.File
	expected Member
	hash     hash.Hash
	read     int64
	done     bool
	failed   error
}

func OpenMember(work, key string, expected Member) (*MemberReader, error) {
	file, err := openKey(work, key)
	if err != nil {
		return nil, err
	}
	return &MemberReader{file: file, expected: expected, hash: sha256.New()}, nil
}

func (r *MemberReader) Read(p []byte) (int, error) {
	if r.failed != nil {
		return 0, r.failed
	}
	if r.done {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	remaining := r.expected.Size - r.read
	if remaining == 0 {
		var extra [1]byte
		n, err := r.file.Read(extra[:])
		if n > 0 {
			r.failed = fail(CodeInputChanged, errors.New("record member grew"))
			return 0, r.failed
		}
		if err != nil && !errors.Is(err, io.EOF) {
			r.failed = fail(CodeIO, err)
			return 0, r.failed
		}
		if hex.EncodeToString(r.hash.Sum(nil)) != r.expected.SHA256 {
			r.failed = fail(CodeInputChanged, errors.New("record member digest mismatch"))
			return 0, r.failed
		}
		r.done = true
		return 0, io.EOF
	}
	buf := p
	if int64(len(buf)) > remaining {
		buf = p[:remaining]
	}
	n, err := r.file.Read(buf)
	if n > 0 {
		_, _ = r.hash.Write(buf[:n])
		r.read += int64(n)
	}
	if errors.Is(err, io.EOF) {
		if r.read != r.expected.Size || hex.EncodeToString(r.hash.Sum(nil)) != r.expected.SHA256 {
			r.failed = fail(CodeInputChanged, errors.New("record member changed"))
			return n, r.failed
		}
		r.done = true
		return n, io.EOF
	}
	if err != nil {
		r.failed = fail(CodeIO, err)
		return n, r.failed
	}
	return n, nil
}

func (r *MemberReader) Close() error {
	if r.file == nil {
		return r.failed
	}
	err := r.file.Close()
	r.file = nil
	if r.failed != nil {
		return r.failed
	}
	if err != nil {
		return fail(CodeIO, err)
	}
	return nil
}

func openCheckedDir(work string, parts ...string) (*os.File, error) {
	checked, err := build.CheckedDirectory(work)
	if err != nil {
		return nil, mapCustodyError(err)
	}
	if checked != work {
		return nil, fail(CodeUnsafePath, errors.New("work directory is not its real path"))
	}
	dir, err := releaseverify.OpenPrivateDirectory(work)
	if err != nil {
		return nil, mapCustodyError(err)
	}
	current := work
	for _, part := range parts {
		current = filepath.Join(current, part)
		if checkedSub, checkErr := build.CheckedDirectory(current); checkErr != nil {
			_ = dir.Close()
			return nil, mapCustodyError(checkErr)
		} else if checkedSub != current {
			_ = dir.Close()
			return nil, fail(CodeUnsafePath, errors.New("directory is not its real path"))
		}
		fd, openErr := unix.Openat(int(dir.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = dir.Close()
		if openErr != nil {
			return nil, openFailure(openErr)
		}
		next := os.NewFile(uintptr(fd), "private directory")
		if valErr := releaseverify.ValidatePrivateDirectory(next); valErr != nil {
			_ = next.Close()
			return nil, mapCustodyError(valErr)
		}
		dir = next
	}
	return dir, nil
}

func openKey(work, key string) (*os.File, error) {
	if !validKey(key) {
		return nil, fail(CodeUnsafePath, errors.New("unsafe record key"))
	}
	parts := strings.Split(key, "/")
	dir, err := openCheckedDir(work, parts[:len(parts)-1]...)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Openat(int(dir.Fd()), parts[len(parts)-1], unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	_ = dir.Close()
	if err != nil {
		return nil, openFailure(err)
	}
	file := os.NewFile(uintptr(fd), "proof member")
	if err = validatePrivateRegular(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func validatePrivateRegular(file *os.File) error {
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return mapCustodyError(err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &st); err != nil {
		return fail(CodeIO, err)
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return fail(CodeUnsafePath, errors.New("aliased proof file"))
	}
	return nil
}

func mapCustodyError(err error) error {
	if Code(err) == CodeUnsafePath || errors.Is(err, releaseverify.ErrUnsafePath) {
		return fail(CodeUnsafePath, err)
	}
	return fail(CodeIO, err)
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

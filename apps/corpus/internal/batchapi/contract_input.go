package batchapi

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type AuthorizationFiles struct{ Manifest, Bundle, HostBundle []byte }

type authorizationFile struct {
	name  string
	limit int64
	data  *[]byte
}

func (a *AuthorizationFiles) layout() []authorizationFile {
	return []authorizationFile{
		{"host-bundle.tar.gz", 16 << 20, &a.HostBundle},
		{"manifest.json", 1 << 20, &a.Manifest},
		{"manifest.sigstore.json", 2 << 20, &a.Bundle},
	}
}

func (a AuthorizationFiles) equal(b AuthorizationFiles) bool {
	return bytes.Equal(a.Manifest, b.Manifest) && bytes.Equal(a.Bundle, b.Bundle) && bytes.Equal(a.HostBundle, b.HostBundle)
}

func ReadAuthorizationDirectory(dir string) (AuthorizationFiles, error) {
	files, err := readAuthorizationDirectory(dir)
	return files, redact(err, pathLabel{dir, "the authorization directory"})
}

func readAuthorizationDirectory(dir string) (AuthorizationFiles, error) {
	if dir == "" || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" {
		return AuthorizationFiles{}, contractError(releaseverify.AuthorizationUnverified, "the authorization directory must be a clean absolute path")
	}
	parent, err := openInputDirectory(dir)
	if err != nil {
		return AuthorizationFiles{}, contractCause(releaseverify.AuthorizationUnverified, "open the authorization directory", err)
	}
	defer func() { _ = parent.Close() }()
	var files AuthorizationFiles
	if err = exactEntries(parent, files.layout()); err != nil {
		return AuthorizationFiles{}, contractCause(releaseverify.AuthorizationUnverified, "check the authorization directory", err)
	}
	for _, f := range files.layout() {
		if *f.data, err = readAuthorizationFile(parent, f.name, f.limit, nil); err != nil {
			return AuthorizationFiles{}, contractCause(releaseverify.AuthorizationUnverified, "read "+f.name, err)
		}
	}
	return files, nil
}

func openInputDirectory(path string) (*os.File, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("unsafe ancestor: %w", checkErr)
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if errors.Is(openErr, unix.ENOTDIR) || errors.Is(openErr, unix.ELOOP) {
			return nil, errors.New("a path component is a symlink or not a directory")
		}
		if openErr != nil {
			return nil, openErr
		}
		var st unix.Stat_t
		if statErr := unix.Fstat(next, &st); statErr != nil || (sticky && st.Uid != uint32(os.Getuid())) {
			_ = unix.Close(next)
			return nil, errors.New("unsafe sticky directory child")
		}
		fd = next
	}
	if sticky, err := releaseverify.CheckDirectoryAncestor(fd); err != nil || sticky {
		_ = unix.Close(fd)
		return nil, errors.New("the directory is writable by others")
	}
	return os.NewFile(uintptr(fd), "authorization directory"), nil
}

func exactEntries(dir *os.File, layout []authorizationFile) error {
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	if !slices.EqualFunc(names, layout, func(n string, f authorizationFile) bool { return n == f.name }) {
		return errors.New("the directory must hold exactly manifest.json, manifest.sigstore.json and host-bundle.tar.gz")
	}
	return nil
}

func readAuthorizationFile(parent *os.File, name string, limit int64, private func(*os.File) error) ([]byte, error) {
	f, err := openAt(parent, name, unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if err = ignoringEINTR(func() error { return unix.Fstat(int(f.Fd()), &st) }); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Getuid()) {
		return nil, errors.New("not a regular file owned by this account")
	}
	if private != nil {
		if st.Nlink != 1 {
			return nil, errors.New("the file has more than one link")
		}
		if err = private(f); err != nil {
			return nil, err
		}
	}
	data, overflow, err := readBounded(f, limit)
	switch {
	case err != nil:
		return nil, err
	case overflow:
		return nil, fmt.Errorf("larger than %d bytes", limit)
	case len(data) == 0:
		return nil, errors.New("empty")
	}
	return data, nil
}

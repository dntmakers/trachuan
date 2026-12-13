package sgreplay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"golang.org/x/sys/unix"
)

const maxFiles = 10000
const maxPage = sgcache.MaxBytes

type page struct {
	name string
	size int64
	hash string
}
type inventory struct {
	dir   string
	pages []page
}

func validName(s string) bool {
	if len(s) < 6 || len(s) > 200 || !strings.HasSuffix(s, ".html") {
		return false
	}
	for _, c := range s {
		if c < 0x20 || c > 0x7e || c == '/' || c == '\\' {
			return false
		}
	}
	return s[0] != '.'
}

func openDirectory(path string) (int, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return -1, fmt.Errorf("invalid directory")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open root: %w", err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		next, e := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if e != nil {
			return -1, fmt.Errorf("open inventory: %w", e)
		}
		fd = next
	}
	return fd, nil
}

func readPage(ctx context.Context, fd int, name string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open page: %w", err)
	}
	f := os.NewFile(uintptr(n), name)
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if err = unix.Fstat(n, &st); err != nil {
		return nil, fmt.Errorf("stat page: %w", err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 || st.Size < 0 || st.Size > maxPage {
		return nil, fmt.Errorf("invalid page")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxPage+1))
	if err != nil {
		return nil, fmt.Errorf("read page: %w", err)
	}
	if int64(len(body)) != st.Size || len(body) > maxPage {
		return nil, fmt.Errorf("page changed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return body, nil
}

func freeze(ctx context.Context, dir string) (inventory, error) {
	fd, err := openDirectory(dir)
	if err != nil {
		return inventory{}, err
	}
	f := os.NewFile(uintptr(fd), dir)
	defer func() { _ = f.Close() }()
	names, err := f.Readdirnames(maxFiles + 1)
	if err != nil && err != io.EOF {
		return inventory{}, fmt.Errorf("list inventory: %w", err)
	}
	if len(names) == 0 || len(names) > maxFiles {
		return inventory{}, fmt.Errorf("invalid inventory size")
	}
	sort.Strings(names)
	inv := inventory{dir: dir, pages: make([]page, 0, len(names))}
	for _, name := range names {
		if !validName(name) {
			return inventory{}, fmt.Errorf("invalid page name")
		}
		body, e := readPage(ctx, fd, name)
		if e != nil {
			return inventory{}, e
		}
		hash := sha256.Sum256(body)
		inv.pages = append(inv.pages, page{name, int64(len(body)), hex.EncodeToString(hash[:])})
	}
	return inv, nil
}

func (i inventory) verify(ctx context.Context) error {
	next, err := freeze(ctx, i.dir)
	if err != nil {
		return err
	}
	if len(i.pages) != len(next.pages) {
		return fmt.Errorf("inventory changed")
	}
	for n := range i.pages {
		if i.pages[n] != next.pages[n] {
			return fmt.Errorf("inventory changed")
		}
	}
	return nil
}

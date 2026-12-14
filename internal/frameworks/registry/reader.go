package registry

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"

	"golang.org/x/sys/unix"
)

func validPath(p string) bool {
	if p == "" || strings.Contains(p, "\\") || strings.HasPrefix(p, "/") || path.Clean(p) != p || p == "." {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." || part == "." || part == "" {
			return false
		}
	}
	return true
}

func (r *Registry) Read(name string, table parse.Table) ([]byte, error) {
	return r.ReadAt(os.Getenv("FRAMEWORKS_SOURCE_DIR"), name, table)
}

func (r *Registry) ReadAt(dir, name string, table parse.Table) ([]byte, error) {
	for _, framework := range r.Frameworks {
		for _, file := range framework.Files {
			if file.Path == name {
				return r.ReadResolvedAt(dir, file, name, table)
			}
		}
	}
	return nil, fmt.Errorf("unregistered source path")
}

func (r *Registry) ReadResolvedAt(dir string, file File, name string, table parse.Table) ([]byte, error) {
	if !validPath(file.Path) || !validPath(name) {
		return nil, fmt.Errorf("invalid source path")
	}
	if dir == "" {
		return nil, fmt.Errorf("FRAMEWORKS_SOURCE_DIR is empty")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open source directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	parent, err := root.OpenFile(path.Dir(name), os.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, fmt.Errorf("open source parent: %w", err)
	}
	defer func() { _ = parent.Close() }()
	resolved, err := resolvedSourcePath(root, parent, name)
	if err != nil {
		return nil, err
	}
	var owner *Framework
	for i := range r.Frameworks {
		for _, candidate := range r.Frameworks[i].Files {
			if candidate.Path != file.Path {
				if candidate.Path == name || candidate.Path == resolved {
					return nil, fmt.Errorf("ambiguous source path")
				}
				continue
			}
			if candidate != file || owner != nil {
				return nil, fmt.Errorf("ambiguous source file")
			}
			owner = &r.Frameworks[i]
		}
	}
	if owner == nil {
		return nil, fmt.Errorf("unregistered source file")
	}
	if err = owner.validateCISBinding(table); err != nil {
		return nil, fmt.Errorf("invalid benchmark source binding: %w", err)
	}
	fd, err := unix.Openat(int(parent.Fd()), path.Base(resolved), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open source file: %w", err)
	}
	f := os.NewFile(uintptr(fd), resolved)
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat source file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != file.Size {
		return nil, fmt.Errorf("invalid source file size or type")
	}
	data, err := io.ReadAll(io.LimitReader(f, file.Size+1))
	if err != nil {
		return nil, fmt.Errorf("read source file: %w", err)
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != file.Size || fmt.Sprintf("%x", sum) != file.SHA256 {
		return nil, fmt.Errorf("source file integrity mismatch")
	}
	return data, nil
}

func resolvedSourcePath(root *os.Root, parent *os.File, name string) (string, error) {
	if path.Dir(name) == "." {
		return name, nil
	}
	base, err := filepath.EvalSymlinks(root.Name())
	if err != nil {
		return "", fmt.Errorf("resolve source root: %w", err)
	}
	target, err := filepath.EvalSymlinks(filepath.Join(base, path.Dir(name)))
	if err != nil {
		return "", fmt.Errorf("resolve source parent: %w", err)
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("source file outside source directory")
	}
	resolved := path.Join(filepath.ToSlash(rel), path.Base(name))
	if !validPath(resolved) {
		return "", fmt.Errorf("invalid source path")
	}
	opened, err := parent.Stat()
	if err != nil {
		return "", fmt.Errorf("stat source parent: %w", err)
	}
	checked, err := root.Lstat(rel)
	if err != nil || !os.SameFile(opened, checked) {
		return "", fmt.Errorf("source parent changed")
	}
	return resolved, nil
}

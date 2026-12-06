package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

type memberWalk struct {
	entries    map[string]string
	names      []string
	allowEmpty string
	visit      func(dirfd int, name, path, digest string) error
	seen       map[string]bool
}

func newMemberWalk(entries map[string]string, allowEmpty string, visit func(dirfd int, name, path, digest string) error) *memberWalk {
	return &memberWalk{entries: entries, names: sortedMembers(entries), allowEmpty: allowEmpty, visit: visit, seen: make(map[string]bool, len(entries))}
}

func (w *memberWalk) complete() error {
	if len(w.seen) != len(w.entries) {
		return fmt.Errorf("artifact has missing members")
	}
	return nil
}

func (w *memberWalk) run(ctx context.Context, fd int, prefix string) (err error) {
	dup, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(dup), prefix)
	defer func() { err = errors.Join(err, dir.Close()) }()
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		names, readErr := dir.Readdirnames(64)
		for _, name := range names {
			if err = ctx.Err(); err != nil {
				return err
			}
			path := prefix + name
			if path == manifestName {
				continue
			}
			var stat unix.Stat_t
			if err = unix.Fstatat(fd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return fmt.Errorf("inspect %s: %w", path, err)
			}
			if stat.Mode&unix.S_IFMT == unix.S_IFDIR {
				if err = w.descend(ctx, fd, name, path); err != nil {
					return err
				}
				continue
			}
			digest, ok := w.entries[path]
			if !ok {
				return fmt.Errorf("%w: %s", ErrUnlistedMember, path)
			}
			if stat.Mode&unix.S_IFMT != unix.S_IFREG {
				return fmt.Errorf("artifact member %s is not regular", path)
			}
			if err = w.visit(fd, name, path, digest); err != nil {
				return fmt.Errorf("verify %s: %w", path, err)
			}
			w.seen[path] = true
		}
		if readErr == io.EOF {
			return ctx.Err()
		}
		if readErr != nil {
			return fmt.Errorf("read artifact directory: %w", readErr)
		}
	}
}

func (w *memberWalk) descend(ctx context.Context, fd int, name, path string) error {
	childPrefix := path + "/"
	index := sort.SearchStrings(w.names, childPrefix)
	if path != w.allowEmpty && (index == len(w.names) || !strings.HasPrefix(w.names[index], childPrefix)) {
		return fmt.Errorf("unexpected artifact directory %q", path)
	}
	child, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	return errors.Join(w.run(ctx, child, childPrefix), unix.Close(child))
}

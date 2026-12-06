package adminportal

import (
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

type Listener struct {
	*net.UnixListener
	lock *os.File
	path string
	info os.FileInfo
	once sync.Once
	err  error
}

func Listen(path string) (*Listener, error) {
	fd, err := unix.Open(path+".lock", unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, fmt.Errorf("open listener lock: %w", err)
	}
	lock := os.NewFile(uintptr(fd), path+".lock")
	fail := func(err error) (*Listener, error) { _ = lock.Close(); return nil, err }
	info, err := lock.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fail(errors.New("invalid listener lock"))
	}
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fail(fmt.Errorf("lock listener: %w", err))
	}
	info, err = os.Lstat(path)
	if err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || info.Mode()&os.ModeSocket == 0 || stat.Uid != uint32(os.Geteuid()) {
			return fail(errors.New("invalid existing socket"))
		}
		conn, dialErr := net.Dial("unix", path)
		if dialErr == nil {
			_ = conn.Close()
			return fail(errors.New("listener already active"))
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return fail(fmt.Errorf("probe existing socket: %w", dialErr))
		}
		current, statErr := os.Lstat(path)
		if statErr != nil || !os.SameFile(info, current) {
			return fail(errors.New("socket changed"))
		}
		if err = os.Remove(path); err != nil {
			return fail(fmt.Errorf("remove stale socket: %w", err))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(fmt.Errorf("inspect socket: %w", err))
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fail(fmt.Errorf("bind socket: %w", err))
	}
	listener.SetUnlinkOnClose(false)
	info, err = os.Lstat(path)
	if err != nil {
		_ = listener.Close()
		return fail(fmt.Errorf("inspect bound socket: %w", err))
	}
	if err = os.Chmod(path, 0660); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return fail(fmt.Errorf("chmod socket: %w", err))
	}
	return &Listener{UnixListener: listener, lock: lock, path: path, info: info}, nil
}

func (l *Listener) Close() error {
	l.once.Do(func() {
		l.err = l.UnixListener.Close()
		info, err := os.Lstat(l.path)
		if err == nil && os.SameFile(l.info, info) {
			l.err = errors.Join(l.err, os.Remove(l.path))
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			l.err = errors.Join(l.err, err)
		}
		l.err = errors.Join(l.err, l.lock.Close())
	})
	return l.err
}

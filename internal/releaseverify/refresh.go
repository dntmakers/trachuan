package releaseverify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

func accountHome() (string, error) {
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || u.HomeDir == "" {
		return "", errors.New("cannot locate account home")
	}
	return u.HomeDir, nil
}
func Refresh(ctx context.Context) error {
	home, err := accountHome()
	if err != nil {
		return err
	}
	return refresh(ctx, home, func(dir string) (string, error) {
		path := filepath.Join(dir, "cosign")
		if err := stageCosign(os.Getenv("CORPUS_COSIGN"), path); err != nil {
			return "", err
		}
		return path, nil
	}, runCommand)
}
func refresh(ctx context.Context, home string, executable func(string) (string, error), runner commandRunner) error {
	m, err := openManaged(home, true)
	if err != nil {
		return err
	}
	defer m.Close()
	lockFD, err := unix.Openat(int(m.dir.Fd()), "refresh.lock", unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0600)
	if err != nil {
		return errors.New("cannot open refresh lock")
	}
	lock := os.NewFile(uintptr(lockFD), "refresh lock")
	defer func() { _ = lock.Close() }()
	if err = checkOwned(lockFD, unix.S_IFREG, 0600, true); err != nil {
		return err
	}
	if err = unix.Flock(lockFD, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errors.New("trust refresh already running")
	}
	defer func() { _ = unix.Flock(lockFD, unix.LOCK_UN) }()
	if err = checkOwned(int(m.dir.Fd()), unix.S_IFDIR, 0700, true); err != nil {
		return err
	}
	if err = checkOwned(int(m.cache.Fd()), unix.S_IFDIR, 0700, true); err != nil {
		return err
	}
	if err = checkCache(int(m.cache.Fd()), 0); err != nil {
		return err
	}
	if _, err = m.root(true); err != nil {
		return err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return errors.New("cannot stage trust root")
	}
	name := ".trusted-root-" + hex.EncodeToString(random[:])
	if err = unix.Mkdirat(int(m.dir.Fd()), name, 0700); err != nil {
		return errors.New("cannot create root staging directory")
	}
	defer func() { _ = unix.Unlinkat(int(m.dir.Fd()), name, unix.AT_REMOVEDIR) }()
	stageFD, err := unix.Openat(int(m.dir.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("cannot open root staging directory")
	}
	stage := os.NewFile(uintptr(stageFD), "root staging directory")
	defer func() { _ = stage.Close() }()
	preserveBackup := false
	defer func() {
		_ = unix.Unlinkat(stageFD, "root.json", 0)
		if !preserveBackup {
			_ = unix.Unlinkat(stageFD, "previous", 0)
		}
	}()
	if err = checkOwned(stageFD, unix.S_IFDIR, 0700, true); err != nil {
		return err
	}
	fd, err := unix.Openat(stageFD, "root.json", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("cannot stage trust root")
	}
	_ = unix.Close(fd)
	temp, err := os.MkdirTemp(m.path, "trachuan-refresh-")
	if err != nil {
		return errors.New("cannot create refresh directory")
	}
	defer func() { _ = os.RemoveAll(temp) }()
	exe, err := executable(temp)
	if err != nil {
		return errors.New("cannot prepare cosign")
	}
	args := []string{"trusted-root", "create", "--with-default-services", "--out", filepath.Join(m.path, name, "root.json")}
	env := []string{"HOME=" + temp, "TMPDIR=" + temp, "PATH=/usr/bin:/bin", "TUF_ROOT=" + m.cachePath, "TUF_MIRROR=https://tuf-repo-cdn.sigstore.dev"}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err = runner(deadline, exe, args, nil, env); err != nil {
		return errors.New("trust refresh failed")
	}
	if err = checkOwned(int(m.dir.Fd()), unix.S_IFDIR, 0700, true); err != nil {
		return err
	}
	if err = checkOwned(int(m.cache.Fd()), unix.S_IFDIR, 0700, true); err != nil {
		return err
	}
	if err = checkOwned(stageFD, unix.S_IFDIR, 0700, true); err != nil {
		return err
	}
	if err = checkCache(int(m.cache.Fd()), 0); err != nil {
		return err
	}
	staged, err := unix.Openat(stageFD, "root.json", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return errors.New("cannot open staged trust root")
	}
	f := os.NewFile(uintptr(staged), "staged root")
	defer func() { _ = f.Close() }()
	if err = checkOwned(staged, unix.S_IFREG, 0600, true); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(f, 2*1024*1024+1))
	if err != nil || !trustedRootFormat(b) {
		return errors.New("invalid staged trust root")
	}
	if err = f.Sync(); err != nil {
		return errors.New("cannot sync staged trust root")
	}
	linkErr := unix.Linkat(int(m.dir.Fd()), "trusted_root.json", stageFD, "previous", 0)
	if linkErr != nil && !errors.Is(linkErr, unix.ENOENT) {
		return errors.New("cannot preserve trust root")
	}
	hadPrevious := linkErr == nil
	if err = unix.Renameat(stageFD, "root.json", int(m.dir.Fd()), "trusted_root.json"); err != nil {
		return errors.New("cannot publish trust root")
	}
	checked, checkErr := openManaged(home, false)
	if checkErr == nil {
		var original, reopened unix.Stat_t
		checkErr = unix.Fstat(int(m.dir.Fd()), &original)
		if checkErr == nil {
			checkErr = unix.Fstat(int(checked.dir.Fd()), &reopened)
		}
		if checkErr == nil && (original.Dev != reopened.Dev || original.Ino != reopened.Ino) {
			checkErr = errors.New("managed directory changed")
		}
		if checkErr == nil {
			checkErr = unix.Fstat(int(m.cache.Fd()), &original)
		}
		if checkErr == nil {
			checkErr = unix.Fstat(int(checked.cache.Fd()), &reopened)
		}
		if checkErr == nil && (original.Dev != reopened.Dev || original.Ino != reopened.Ino) {
			checkErr = errors.New("trust cache changed")
		}
		checked.Close()
	}
	if checkErr != nil {
		var restoreErr error
		if hadPrevious {
			restoreErr = unix.Renameat(stageFD, "previous", int(m.dir.Fd()), "trusted_root.json")
		} else {
			restoreErr = unix.Unlinkat(int(m.dir.Fd()), "trusted_root.json", 0)
		}
		if restoreErr != nil {
			preserveBackup = hadPrevious
			return errors.New("trust root recheck and restoration failed")
		}
		return errors.New("trust root recheck failed")
	}
	return nil
}
func trustedRootFormat(b []byte) bool {
	if len(b) == 0 || len(b) > 2*1024*1024 {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	v, err := readValue(d)
	if err != nil {
		return false
	}
	if _, err = d.Token(); err != io.EOF {
		return false
	}
	m, ok := v.(map[string]any)
	return ok && m["mediaType"] == "application/vnd.dev.sigstore.trustedroot+json;version=0.1"
}

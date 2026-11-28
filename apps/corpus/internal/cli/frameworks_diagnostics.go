package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func writeFrameworkDiagnostics(work string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if !filepath.IsAbs(work) || filepath.Clean(work) != work {
		return errors.New("invalid diagnostics root")
	}
	resolved, err := filepath.EvalSymlinks(work)
	if err != nil || resolved != work {
		return errors.New("invalid diagnostics root")
	}
	checked, err := build.CheckedDirectory(work)
	if err != nil || checked != work {
		return errors.New("unsafe diagnostics root")
	}
	root, err := releaseverify.OpenPrivateDirectory(work)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err = unix.Mkdirat(int(root.Fd()), "diagnostics", 0700); err != nil && !errors.Is(err, unix.EEXIST) {
		return err
	}
	fd, err := unix.Openat(int(root.Fd()), "diagnostics", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(fd), "diagnostics")
	defer func() { _ = dir.Close() }()
	path := filepath.Join(work, "diagnostics")
	checked, err = build.CheckedDirectory(path)
	if err != nil || checked != path {
		return errors.New("unsafe diagnostics directory")
	}
	verified, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = verified.Close() }()
	a, err1 := dir.Stat()
	b, err2 := verified.Stat()
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		return errors.New("diagnostics directory changed")
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return err
	}
	name := fmt.Sprintf("%s-%s.log", time.Now().UTC().Format("20060102T150405.000000000Z"), hex.EncodeToString(random))
	fd, err = unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), "diagnostic file")
	defer func() { _ = file.Close() }()
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(data)
	}
	if err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), name, 0)
		return err
	}
	return nil
}

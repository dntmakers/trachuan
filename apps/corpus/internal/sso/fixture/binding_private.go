package fixture

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func rejectBindingFile(dir *os.File, name string, file *os.File, created bool, cause error) error {
	var cleanupErr error
	if created {
		cleanupErr = discardCreatedFile(dir, name, file)
	}
	return errors.Join(cause, cleanupErr, file.Close())
}

func discardCreatedFile(dir *os.File, name string, file *os.File) error {
	var opened, current unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &opened); err != nil {
		return err
	}
	if err := unix.Fstatat(int(dir.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if opened.Dev != current.Dev || opened.Ino != current.Ino || current.Uid != uint32(os.Getuid()) || current.Nlink != 1 || current.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("created file changed")
	}
	if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil {
		return err
	}
	return dir.Sync()
}

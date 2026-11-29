package ocr

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func statBundleDevice(file *os.File) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil
}

func sameBundleDevice(stat func(*os.File) (uint64, error), ledger *os.File, dirs ...*os.File) error {
	if stat == nil {
		stat = statBundleDevice
	}
	device, err := stat(ledger)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		other, e := stat(dir)
		if e != nil {
			return e
		}
		if other != device {
			return errors.New("bundle directory on another device")
		}
	}
	return nil
}

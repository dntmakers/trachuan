package output

import (
	"os"

	"golang.org/x/sys/unix"
)

func ProtectProcess() (*os.File, *os.File, func(), error) {
	outfd, err := unix.Dup(1)
	if err != nil {
		return nil, nil, nil, err
	}
	unix.CloseOnExec(outfd)
	errfd, err := unix.Dup(2)
	if err != nil {
		_ = unix.Close(outfd)
		return nil, nil, nil, err
	}
	unix.CloseOnExec(errfd)
	sink, err := unix.Open("/dev/null", unix.O_WRONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Close(outfd)
		_ = unix.Close(errfd)
		return nil, nil, nil, err
	}
	defer func() { _ = unix.Close(sink) }()
	if err = unix.Dup2(sink, 1); err == nil {
		err = unix.Dup2(sink, 2)
	}
	if err != nil {
		_ = unix.Dup2(outfd, 1)
		_ = unix.Dup2(errfd, 2)
		_ = unix.Close(outfd)
		_ = unix.Close(errfd)
		return nil, nil, nil, err
	}
	out := os.NewFile(uintptr(outfd), "frameworks stdout")
	errout := os.NewFile(uintptr(errfd), "frameworks stderr")
	restore := func() {
		_ = unix.Dup2(outfd, 1)
		_ = unix.Dup2(errfd, 2)
	}
	return out, errout, restore, nil
}

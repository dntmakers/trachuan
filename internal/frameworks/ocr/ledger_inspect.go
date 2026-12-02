package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func inspectOCRRoot(work string) error {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr"))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 100_000 {
		return errors.New("invalid OCR root")
	}
	for _, name := range names {
		switch name {
		case "ledger.jsonl":
		case "handoff-results":
			if err := inspectHandoffDirectory(filepath.Join(work, "ocr", name)); err != nil {
				return err
			}
		case "pages", "calls", "vision", "check", "review", "retired", "overrun-approvals", "activation", "agent", "agent-results", "agent-bundles", "correction", "correction-results", "handoff", "acceptance":
			child, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr", name))
			if err != nil {
				return errors.New("invalid OCR directory")
			}
			_ = child.Close()
		default:
			return errors.New("unidentified OCR state")
		}
	}
	return nil
}

func inspectManagedEntries(lock *managedLock) error { return inspectManagedDirectory(lock.dir) }

func inspectManagedDirectory(dir *os.File) error {
	raw, err := unix.Openat(int(dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	fd := os.NewFile(uintptr(raw), "OCR managed directory")
	defer func() { _ = fd.Close() }()
	names, err := fd.Readdirnames(-1)
	if err != nil || len(names) > 1000 {
		return errors.New("invalid managed OCR state")
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") {
			continue
		}
		switch name {
		case "lock", "work-root.json", "ledger-checkpoint.json":
		default:
			return errors.New("unexpected managed OCR state")
		}
	}
	return nil
}

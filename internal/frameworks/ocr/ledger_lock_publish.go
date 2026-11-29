package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func publishBoundLock(ctx context.Context, dir *os.File, work string) (*os.File, error) {
	var st unix.Stat_t
	err := unix.Fstatat(int(dir.Fd()), "lock", &st, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, unix.ENOENT) {
		return nil, errors.New("cannot inspect OCR lock")
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return nil, errors.New("cannot generate ledger identity")
	}
	data, err := json.Marshal(lockBinding{Version: 1, WorkRoot: work, LedgerID: hex.EncodeToString(id)})
	if err != nil {
		return nil, errors.New("cannot encode OCR lock binding")
	}
	nameBytes := make([]byte, 16)
	if _, err = rand.Read(nameBytes); err != nil {
		return nil, errors.New("cannot generate OCR state name")
	}
	if err = checkLedgerWrite(ctx); err != nil {
		return nil, err
	}
	name := ".ocr-state-" + hex.EncodeToString(nameBytes)
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, errors.New("cannot create OCR lock state")
	}
	file := os.NewFile(uintptr(fd), "OCR temporary state")
	transferred, locked := false, false
	defer func() {
		if !transferred {
			if locked {
				var opened, entry unix.Stat_t
				if unix.Fstat(fd, &opened) == nil && unix.Fstatat(int(dir.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW) == nil && opened.Dev == entry.Dev && opened.Ino == entry.Ino && opened.Nlink == 1 {
					_ = unix.Unlinkat(int(dir.Fd()), name, 0)
				}
			}
			_ = file.Close()
		}
	}()
	if err = flockLedger(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, fmt.Errorf("lock OCR temporary state: %w", err)
	}
	locked = true
	n, err := file.Write(data)
	if err != nil || n != len(data) {
		return nil, errors.New("cannot write OCR lock binding")
	}
	if syncFile(file) != nil {
		return nil, errors.New("cannot sync OCR lock binding")
	}
	sequence, err := beginLedgerSequence(ctx, nil)
	if err != nil {
		return nil, err
	}
	if err = sequence.publishBoundLock(dir, name, file); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return nil, nil
		}
		return nil, err
	}
	transferred = true
	return file, nil
}

func (s *ledgerSequence) publishBoundLock(dir *os.File, name string, file *os.File) error {
	if err := renamePublished(int(dir.Fd()), name, "lock", false); err != nil {
		return fmt.Errorf("publish OCR lock: %w", err)
	}
	var opened, published unix.Stat_t
	if unix.Fstat(int(file.Fd()), &opened) != nil || unix.Fstatat(int(dir.Fd()), "lock", &published, unix.AT_SYMLINK_NOFOLLOW) != nil || opened.Dev != published.Dev || opened.Ino != published.Ino || opened.Nlink != 1 {
		return errors.New("OCR lock changed during publication")
	}
	if syncDirectory(dir) != nil || syncFile(file) != nil {
		return errors.New("cannot sync OCR lock")
	}
	return nil
}

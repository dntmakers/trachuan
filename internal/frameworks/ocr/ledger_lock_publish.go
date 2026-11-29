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

func publishBoundLock(ctx context.Context, dir *os.File, work string) (bool, bool, error) {
	var st unix.Stat_t
	err := unix.Fstatat(int(dir.Fd()), "lock", &st, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		return false, false, nil
	}
	if !errors.Is(err, unix.ENOENT) {
		return false, false, errors.New("cannot inspect OCR lock")
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return false, false, errors.New("cannot generate ledger identity")
	}
	data, err := json.Marshal(lockBinding{Version: 1, WorkRoot: work, LedgerID: hex.EncodeToString(id)})
	if err != nil {
		return false, false, errors.New("cannot encode OCR lock binding")
	}
	nameBytes := make([]byte, 16)
	if _, err = rand.Read(nameBytes); err != nil {
		return false, false, errors.New("cannot generate OCR state name")
	}
	if err = checkLedgerWrite(ctx); err != nil {
		return false, false, err
	}
	name := ".ocr-state-" + hex.EncodeToString(nameBytes)
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return false, false, errors.New("cannot create OCR lock state")
	}
	file := os.NewFile(uintptr(fd), "OCR temporary state")
	defer func() { _ = file.Close(); _ = unix.Unlinkat(int(dir.Fd()), name, 0) }()
	n, err := file.Write(data)
	if err != nil || n != len(data) {
		return false, true, errors.New("cannot write OCR lock binding")
	}
	if syncFile(file) != nil || file.Close() != nil {
		return false, true, errors.New("cannot sync OCR lock binding")
	}
	sequence, err := beginLedgerSequence(ctx, nil)
	if err != nil {
		return false, false, err
	}
	if err = sequence.publishBoundLock(dir, name); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return false, false, nil
		}
		return false, true, err
	}
	return true, true, nil
}

func (s *ledgerSequence) publishBoundLock(dir *os.File, name string) error {
	if err := renamePublished(int(dir.Fd()), name, "lock", false); err != nil {
		return fmt.Errorf("publish OCR lock: %w", err)
	}
	if syncDirectory(dir) != nil || syncPrivateAt(dir, "lock") != nil {
		return errors.New("cannot sync OCR lock")
	}
	return nil
}

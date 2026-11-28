package ocr

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func prepareInitialLedger(workDir *os.File, work string, now time.Time) error {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return errors.New("cannot generate OCR temporary name")
	}
	name := ".ocr-init-" + hex.EncodeToString(random)
	if err := unix.Mkdirat(int(workDir.Fd()), name, 0700); err != nil {
		return errors.New("cannot create OCR temporary directory")
	}
	fd, err := unix.Openat(int(workDir.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("cannot open OCR temporary directory")
	}
	dir := os.NewFile(uintptr(fd), "OCR temporary directory")
	published := false
	var created unix.Stat_t
	captured := false
	defer func() {
		var opened, entry, file unix.Stat_t
		sameDir := !published && unix.Fstat(fd, &opened) == nil && unix.Fstatat(int(workDir.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW) == nil && opened.Dev == entry.Dev && opened.Ino == entry.Ino
		if sameDir && captured && unix.Fstatat(fd, "ledger.jsonl", &file, unix.AT_SYMLINK_NOFOLLOW) == nil && file.Dev == created.Dev && file.Ino == created.Ino && file.Nlink == 1 {
			_ = unix.Unlinkat(fd, "ledger.jsonl", 0)
		}
		_ = dir.Close()
		if sameDir {
			_ = unix.Unlinkat(int(workDir.Fd()), name, unix.AT_REMOVEDIR)
		}
	}()
	if _, err = rand.Read(random); err != nil {
		return errors.New("cannot generate ledger identity")
	}
	id := hex.EncodeToString(random)
	if _, err = rand.Read(random); err != nil {
		return errors.New("cannot generate run identity")
	}
	data, err := json.Marshal(ledgerRecord{Kind: "init", Protocol: "body_approval_v1", RunID: hex.EncodeToString(random), LedgerID: id, WorkRoot: work, At: now.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return errors.New("cannot encode ledger")
	}
	if err = writeExclusiveAt(dir, "ledger.jsonl", append(data, '\n')); err != nil {
		return err
	}
	if err = unix.Fstatat(fd, "ledger.jsonl", &created, unix.AT_SYMLINK_NOFOLLOW); err != nil || created.Nlink != 1 || created.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("invalid staged OCR genesis")
	}
	captured = true
	if err = renamePublished(int(workDir.Fd()), name, "ocr", false); err != nil {
		return errors.New("cannot publish OCR ledger directory")
	}
	published = true
	if err = syncDirectory(workDir); err != nil {
		return errors.New("cannot sync OCR work root")
	}
	if err = syncPrivateAt(dir, "ledger.jsonl"); err != nil {
		return errors.New("cannot flush OCR work volume")
	}
	return nil
}

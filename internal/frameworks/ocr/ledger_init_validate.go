package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func validateInitState(managed, work string) error {
	if err := canonicalDirectory(work); err != nil {
		return err
	}
	managedDir, err := releaseverify.OpenPrivateDirectory(managed)
	if err != nil {
		return err
	}
	defer func() { _ = managedDir.Close() }()
	if inspectErr := inspectManagedDirectory(managedDir); inspectErr != nil {
		return inspectErr
	}
	workDir, err := releaseverify.OpenPrivateDirectory(work)
	if err != nil {
		return err
	}
	defer func() { _ = workDir.Close() }()
	a, e1 := managedDir.Stat()
	b, e2 := workDir.Stat()
	if e1 != nil || e2 != nil || os.SameFile(a, b) {
		return errors.New("invalid OCR work root")
	}
	var st unix.Stat_t
	if statErr := unix.Fstatat(int(managedDir.Fd()), "work-root.json", &st, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(statErr, unix.ENOENT) {
		return errors.New("OCR pointer already exists or cannot be inspected")
	}
	cpErr := unix.Fstatat(int(managedDir.Fd()), "ledger-checkpoint.json", &st, unix.AT_SYMLINK_NOFOLLOW)
	if cpErr != nil && !errors.Is(cpErr, unix.ENOENT) {
		return errors.New("cannot inspect OCR checkpoint")
	}
	var checkpoint ledgerCheckpoint
	if cpErr == nil {
		checkpoint, err = readCheckpointAt(managedDir)
		if err != nil {
			return err
		}
	}
	fd, err := unix.Openat(int(workDir.Fd()), "ocr", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		if cpErr == nil {
			return errors.New("checkpoint has no OCR ledger")
		}
		return nil
	}
	if err != nil {
		return errors.New("invalid OCR initialization directory")
	}
	dir := os.NewFile(uintptr(fd), "OCR state directory")
	defer func() { _ = dir.Close() }()
	checked, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr"))
	if err != nil {
		return err
	}
	first, e1 := dir.Stat()
	second, e2 := checked.Stat()
	_ = checked.Close()
	if e1 != nil || e2 != nil || !os.SameFile(first, second) {
		return errors.New("invalid OCR initialization directory")
	}
	if unix.Fstatat(int(managedDir.Fd()), "lock", &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
		return errors.New("initialized OCR state has no lock")
	}
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) != 1 || names[0] != "ledger.jsonl" {
		return errors.New("invalid OCR initialization state")
	}
	content, err := readPrivateAt(dir, "ledger.jsonl", maxLedgerBytes)
	if err != nil {
		return errors.New("invalid OCR initialization state")
	}
	var genesis ledgerRecord
	if json.Unmarshal(bytes.TrimSuffix(content, []byte{'\n'}), &genesis) != nil {
		return errors.New("invalid OCR genesis")
	}
	records, head, err := readLedger(content, genesis.LedgerID, work, liveApprovalReader(work))
	if err != nil || len(records.records) != 1 {
		return errors.New("invalid OCR genesis")
	}
	if cpErr == nil && (checkpoint.LedgerID != genesis.LedgerID || checkpoint.Sequence != 0 || checkpoint.SHA256 != head) {
		return errors.New("invalid OCR initialization checkpoint")
	}
	return nil
}

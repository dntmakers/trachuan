package ocr

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func (s *ledgerSequence) ensureChildDirectory(parent, name string) (string, error) {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return "", errors.New("invalid OCR directory name")
	}
	dir, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	makeErr := unix.Mkdirat(int(dir.Fd()), name, 0700)
	if makeErr != nil && !errors.Is(makeErr, unix.EEXIST) {
		return "", errors.New("cannot create OCR directory")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", errors.New("invalid OCR directory")
	}
	child := os.NewFile(uintptr(fd), "OCR directory")
	defer func() { _ = child.Close() }()
	if makeErr == nil {
		if err = unix.Fchmod(fd, 0700); err != nil {
			return "", errors.New("cannot set OCR directory mode")
		}
		if err = syncDirectory(dir); err != nil {
			return "", errors.New("cannot sync OCR directory")
		}
	}
	path := filepath.Join(parent, name)
	if err := verifyDirectoryIdentity(path, child); err != nil {
		return "", err
	}
	return path, nil
}

func verifyDirectoryIdentity(path string, held *os.File) error {
	current, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = current.Close() }()
	a, e1 := held.Stat()
	b, e2 := current.Stat()
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		return errors.New("OCR directory changed")
	}
	return nil
}

func (l *ledger) verifyState(ledgerHead string, ledgerCount int, checkpointHead string, checkpointSeq uint64) error {
	_, err := l.verifyStateRecords(ledgerHead, ledgerCount, checkpointHead, checkpointSeq)
	return err
}

func (l *ledger) verifyStateRecords(ledgerHead string, ledgerCount int, checkpointHead string, checkpointSeq uint64) (*verifiedRecords, error) {
	if err := l.lock.verify(); err != nil {
		return nil, err
	}
	records, err := l.verifyLedgerFile(ledgerHead, ledgerCount)
	if err != nil {
		return nil, err
	}
	pointer, err := readPrivateAt(l.lock.dir, "work-root.json", 65536)
	if err != nil || !bytes.Equal(pointer, l.pointer) {
		return nil, errors.New("OCR work-root pointer changed")
	}
	checkpoint, err := readCheckpointAt(l.lock.dir)
	if err != nil || checkpoint.LedgerID != l.id || checkpoint.Sequence != checkpointSeq || checkpoint.SHA256 != checkpointHead {
		return nil, errors.New("OCR checkpoint changed")
	}
	return records, nil
}

func (l *ledger) verifyLedgerFile(expectedHead string, expectedCount int) (*verifiedRecords, error) {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(l.work, "ocr"))
	if err != nil {
		return nil, errors.New("invalid OCR ledger directory")
	}
	defer func() { _ = dir.Close() }()
	fd, err := unix.Openat(int(dir.Fd()), "ledger.jsonl", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot verify OCR ledger")
	}
	current := os.NewFile(uintptr(fd), "OCR ledger")
	defer func() { _ = current.Close() }()
	if validationErr := releaseverify.ValidatePrivateFile(current); validationErr != nil {
		return nil, validationErr
	}
	first, err1 := l.file.Stat()
	second, err2 := current.Stat()
	var st unix.Stat_t
	if err1 != nil || err2 != nil || !os.SameFile(first, second) || unix.Fstat(fd, &st) != nil || st.Nlink != 1 {
		return nil, errors.New("OCR ledger file changed")
	}
	if first.Size() <= 0 || first.Size() > 32*1024*1024 {
		return nil, errors.New("invalid OCR ledger size")
	}
	data, err := io.ReadAll(io.NewSectionReader(l.file, 0, first.Size()))
	if err != nil {
		return nil, errors.New("cannot verify OCR ledger contents")
	}
	records, head, err := readLedger(data, l.id, l.work, liveApprovalReader(l.work))
	if err != nil || head != expectedHead || len(records.records) != expectedCount {
		return nil, errors.New("OCR ledger contents changed")
	}
	return records, nil
}

func (l *ledger) verifyBeforeCleanup() error {
	if l.lock == nil || l.file == nil || l.failed || len(l.records) == 0 {
		return errors.New("invalid OCR ledger state")
	}
	if err := l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); err != nil {
		return err
	}
	if err := inspectOCRRoot(l.work); err != nil {
		return err
	}
	return inspectManagedEntries(l.lock)
}

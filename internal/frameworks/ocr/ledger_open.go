package ocr

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

var errOCRNotInitialized = errors.New("OCR ledger not initialized")

func openLedgerWithContext(ctx context.Context, managed, work string, clock func() time.Time) (*ledger, error) {
	return openLedgerState(ctx, managed, work, clock, false)
}

func openLedgerState(ctx context.Context, managed, work string, clock func() time.Time, capture bool) (*ledger, error) {
	if capture && canonicalDirectory(work) != nil {
		return nil, errors.New("invalid OCR work root")
	}
	lock, err := lockLedger(ctx, managed, false, "")
	if err != nil {
		if capture && (errors.Is(err, releaseverify.ErrPrivateAncestorMissing) || errors.Is(err, os.ErrNotExist)) {
			return nil, missingLedgerState(managed, work)
		}
		return nil, err
	}
	now := clock()
	var file *os.File
	fail := func() (*ledger, error) {
		if file != nil {
			_ = file.Close()
		}
		_ = lock.Close()
		return nil, errors.New("invalid OCR ledger state")
	}
	if canonicalDirectory(work) != nil {
		return fail()
	}
	if capture {
		_, pointerErr := readPrivateAt(lock.dir, "work-root.json", 65536)
		if errors.Is(pointerErr, os.ErrNotExist) {
			stateErr := missingLedgerState(managed, work)
			if closeErr := lock.Close(); closeErr != nil {
				return nil, closeErr
			}
			return nil, stateErr
		}
		if pointerErr != nil {
			return fail()
		}
	}
	binding, bindingData, err := readLockBinding(lock)
	if err != nil || binding.WorkRoot != work {
		return fail()
	}
	lock.binding = bytes.Clone(bindingData)
	if lock.verify() != nil {
		return fail()
	}
	data, err := readPrivateAt(lock.dir, "work-root.json", 65536)
	if err != nil {
		return fail()
	}
	var pointer ledgerPointer
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&pointer) != nil {
		return fail()
	}
	encoded, err := json.Marshal(pointer)
	if err != nil || !bytes.Equal(encoded, data) || pointer.Version != 1 || pointer.WorkRoot != work || pointer.LedgerID != binding.LedgerID || len(pointer.LedgerID) != 32 {
		return fail()
	}
	decoded, err := hex.DecodeString(pointer.LedgerID)
	if err != nil || hex.EncodeToString(decoded) != pointer.LedgerID {
		return fail()
	}
	stamp, err := time.Parse(time.RFC3339Nano, pointer.CreatedAt)
	if err != nil || stamp.UTC().Format(time.RFC3339Nano) != pointer.CreatedAt {
		return fail()
	}
	ocrDir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr"))
	if err != nil {
		return fail()
	}
	defer func() { _ = ocrDir.Close() }()
	flags := unix.O_RDWR | unix.O_APPEND
	if capture {
		flags = unix.O_RDONLY
	}
	fd, err := unix.Openat(int(ocrDir.Fd()), "ledger.jsonl", flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail()
	}
	file = os.NewFile(uintptr(fd), "OCR ledger")
	if releaseverify.ValidatePrivateFile(file) != nil {
		return fail()
	}
	content, err := io.ReadAll(io.LimitReader(file, 32*1024*1024+1))
	if err != nil || len(content) == 0 || len(content) > 32*1024*1024 {
		return fail()
	}
	verified, head, err := readLedger(content, pointer.LedgerID, work, liveApprovalReader(work))
	if err != nil || verified.records[0].At != pointer.CreatedAt {
		return fail()
	}
	records := verified.records
	checkpoint, err := readCheckpointAt(lock.dir)
	if err != nil || checkpoint.LedgerID != pointer.LedgerID || checkpoint.Sequence >= uint64(len(records)) {
		return fail()
	}
	atCheckpoint, err := json.Marshal(records[checkpoint.Sequence])
	if err != nil || hashLine(atCheckpoint) != checkpoint.SHA256 {
		return fail()
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return fail()
	}
	result := &ledger{ctx: ctx, runID: hex.EncodeToString(random), lock: lock, file: file, id: pointer.LedgerID, pointer: bytes.Clone(data), records: records, head: head, work: work}
	if result.verifyState(head, len(records), checkpoint.SHA256, checkpoint.Sequence) != nil {
		return fail()
	}
	plan, err := result.classifyRecovery(now, true)
	if err != nil {
		return fail()
	}
	defer plan.close()
	if capture {
		if err = ctx.Err(); err != nil {
			_ = file.Close()
			_ = lock.Close()
			return nil, err
		}
		if checkpoint.Sequence != uint64(len(records)-1) || len(plan.results)+len(plan.unsent)+len(plan.uncertain)+len(plan.managedTemps)+len(plan.callTemps)+len(plan.pageTemps) != 0 {
			return fail()
		}
		return result, nil
	}
	if syncDirectory(ocrDir) != nil || syncFile(file) != nil {
		return fail()
	}
	if syncDirectory(lock.dir) != nil || syncPrivateAt(lock.dir, "ledger-checkpoint.json") != nil {
		return fail()
	}
	var sequence *ledgerSequence
	if checkpoint.Sequence < uint64(len(records)-1) {
		if syncFile(file) != nil {
			return fail()
		}
		if lock.verify() != nil {
			return fail()
		}
		sequence, err = result.beginWriteSequence()
		if err != nil {
			_ = file.Close()
			_ = lock.Close()
			return nil, err
		}
		if checkpointErr := sequence.writeCheckpointAt(lock.dir, pointer.LedgerID, uint64(len(records)-1), head); checkpointErr != nil {
			return fail()
		}
	}
	if result.verifyState(head, len(records), head, uint64(len(records)-1)) != nil {
		return fail()
	}
	if sequence == nil {
		sequence, err = result.beginWriteSequence()
		if err != nil {
			_ = file.Close()
			_ = lock.Close()
			return nil, err
		}
	}
	if recoveryErr := sequence.applyRecovery(plan); recoveryErr != nil {
		if errors.Is(recoveryErr, context.Canceled) || errors.Is(recoveryErr, context.DeadlineExceeded) {
			_ = file.Close()
			_ = lock.Close()
			return nil, recoveryErr
		}
		return fail()
	}
	return result, nil
}
func missingLedgerState(managed, work string) error {
	for _, path := range []string{filepath.Join(work, "ocr"), filepath.Join(managed, "work-root.json"), filepath.Join(managed, "ledger-checkpoint.json"), filepath.Join(managed, "lock")} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect OCR ledger state: %w", err)
		}
		if path == filepath.Join(managed, "lock") && info.Mode().IsRegular() && info.Size() == 0 {
			continue
		}
		return errors.New("invalid OCR ledger state")
	}
	return errOCRNotInitialized
}

func (l *ledger) Close() error {
	err1 := l.file.Close()
	err2 := l.lock.Close()
	if err1 != nil || err2 != nil {
		return fmt.Errorf("close OCR ledger: %w", errors.Join(err1, err2))
	}
	return nil
}

var _ io.Closer = (*ledger)(nil)

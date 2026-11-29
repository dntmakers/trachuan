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

func openLedgerWithContext(ctx context.Context, managed, work string, clock func() time.Time) (*ledger, error) {
	lock, err := lockLedger(ctx, managed, false, "")
	if err != nil {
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
	fd, err := unix.Openat(int(ocrDir.Fd()), "ledger.jsonl", unix.O_RDWR|unix.O_APPEND|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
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
func (l *ledger) Close() error {
	err1 := l.file.Close()
	err2 := l.lock.Close()
	if err1 != nil || err2 != nil {
		return fmt.Errorf("close OCR ledger: %w", errors.Join(err1, err2))
	}
	return nil
}

var _ io.Closer = (*ledger)(nil)

package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type ledgerPointer struct {
	Version   int    `json:"version"`
	WorkRoot  string `json:"work_root"`
	LedgerID  string `json:"ledger_id"`
	CreatedAt string `json:"created_at"`
}
type ledgerRecord struct {
	Kind            string `json:"kind"`
	Protocol        string `json:"protocol,omitempty"`
	RunID           string `json:"run_id"`
	Sequence        uint64 `json:"sequence"`
	WorkRoot        string `json:"work_root,omitempty"`
	LedgerID        string `json:"ledger_id,omitempty"`
	ID              string `json:"id,omitempty"`
	Previous        string `json:"previous,omitempty"`
	Code            string `json:"code,omitempty"`
	Version         string `json:"version,omitempty"`
	PDF             string `json:"pdf,omitempty"`
	TermsID         string `json:"terms_id,omitempty"`
	TermsDigest     string `json:"terms_digest,omitempty"`
	At              string `json:"at,omitempty"`
	Reserved        int64  `json:"reserved_microusd,omitempty"`
	Units           int    `json:"units,omitempty"`
	Cost            int64  `json:"cost_microusd,omitempty"`
	Input           int64  `json:"input_tokens,omitempty"`
	Output          int64  `json:"output_tokens,omitempty"`
	Account         string `json:"account,omitempty"`
	Bundle          string `json:"bundle,omitempty"`
	Page            int    `json:"page,omitempty"`
	Image           string `json:"image_sha256,omitempty"`
	Reading         string `json:"reading_sha256,omitempty"`
	Operation       string `json:"operation,omitempty"`
	Parent          string `json:"parent,omitempty"`
	CheckKey        string `json:"check_key,omitempty"`
	InputDigest     string `json:"input_sha256,omitempty"`
	PreflightID     string `json:"preflight_id,omitempty"`
	OverrunApproval string `json:"overrun_approval_sha256,omitempty"`
	Evidence        string `json:"evidence_sha256,omitempty"`
	Failure         string `json:"failure,omitempty"`
}
type ledger struct {
	lock      *managedLock
	file      *os.File
	pointer   []byte
	id        string
	runID     string
	records   []ledgerRecord
	head      string
	failed    bool
	work      string
	retries   map[string]bool
	sizeLimit int64
}

func lockLedger(managed string, create bool) (*managedLock, error) {
	dir, err := releaseverify.OpenPrivateDirectory(managed)
	if err != nil {
		return nil, errors.New("invalid OCR managed directory")
	}
	flags := unix.O_RDWR | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if create {
		var pointer unix.Stat_t
		if statErr := unix.Fstatat(int(dir.Fd()), "work-root.json", &pointer, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(statErr, unix.ENOENT) {
			_ = dir.Close()
			return nil, errors.New("OCR pointer already exists or cannot be inspected")
		}
		flags |= unix.O_CREAT
	}
	fd, err := unix.Openat(int(dir.Fd()), "lock", flags, 0600)
	if err != nil {
		_ = dir.Close()
		return nil, errors.New("cannot open OCR lock")
	}
	f := os.NewFile(uintptr(fd), "OCR lock")
	if err = releaseverify.ValidatePrivateFile(f); err != nil {
		_ = f.Close()
		_ = dir.Close()
		return nil, errors.New("invalid OCR lock")
	}
	if err = unix.Flock(fd, unix.LOCK_EX); err != nil {
		_ = f.Close()
		_ = dir.Close()
		return nil, errors.New("cannot lock OCR ledger")
	}
	if create {
		if syncFile(f) != nil || syncDirectory(dir) != nil {
			_ = f.Close()
			_ = dir.Close()
			return nil, errors.New("cannot sync OCR lock")
		}
	}
	locked := &managedLock{file: f, dir: dir, path: managed}
	if err := locked.verify(); err != nil {
		_ = locked.Close()
		return nil, err
	}
	return locked, nil
}
func canonicalDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("invalid OCR work root")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return errors.New("OCR work root contains links")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return errors.New("invalid OCR work root")
	}
	checked, err := build.CheckedDirectory(path)
	if err != nil || checked != path {
		return errors.New("unsafe OCR work root")
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return errors.New("unsafe OCR work root")
	}
	return dir.Close()
}
func writeExclusive(path string, data []byte) error {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return writeExclusiveAt(dir, filepath.Base(path), data)
}
func writeExclusiveAt(dir *os.File, name string, data []byte) error {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return errors.New("invalid OCR state name")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("cannot create OCR state")
	}
	f := os.NewFile(uintptr(fd), "OCR state")
	defer func() { _ = f.Close() }()
	if _, err = f.Write(data); err != nil {
		return errors.New("cannot write OCR state")
	}
	if err = syncFile(f); err != nil {
		return errors.New("cannot sync OCR state")
	}
	if err = syncDirectory(dir); err != nil {
		return errors.New("cannot sync OCR state directory")
	}
	return nil
}
func initializeLedger(managed, work string, now time.Time) error {
	if err := validateInitState(managed, work); err != nil {
		return err
	}
	lock, err := lockLedger(managed, true)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err = validateInitState(managed, work); err != nil {
		return err
	}
	if err = lock.verify(); err != nil {
		return err
	}
	var pointerStat unix.Stat_t
	if err = unix.Fstatat(int(lock.dir.Fd()), "work-root.json", &pointerStat, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, unix.ENOENT) {
		return errors.New("OCR pointer already exists or cannot be inspected")
	}
	if err = cleanManagedTemps(lock); err != nil {
		return err
	}
	workDir, err := releaseverify.OpenPrivateDirectory(work)
	if err != nil {
		return errors.New("invalid OCR work root")
	}
	defer func() { _ = workDir.Close() }()
	dir := filepath.Join(work, "ocr")
	var ocrStat unix.Stat_t
	if statErr := unix.Fstatat(int(workDir.Fd()), "ocr", &ocrStat, unix.AT_SYMLINK_NOFOLLOW); errors.Is(statErr, unix.ENOENT) {
		if err = prepareInitialLedger(workDir, work, now); err != nil {
			return err
		}
	} else if statErr != nil {
		return errors.New("cannot inspect OCR ledger directory")
	}
	fd, err := unix.Openat(int(workDir.Fd()), "ocr", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("invalid OCR initialization directory")
	}
	ocrDir := os.NewFile(uintptr(fd), "OCR state directory")
	defer func() { _ = ocrDir.Close() }()
	checkedDir, err := releaseverify.OpenPrivateDirectory(dir)
	if err != nil {
		return errors.New("invalid OCR initialization directory")
	}
	a, e1 := ocrDir.Stat()
	b, e2 := checkedDir.Stat()
	_ = checkedDir.Close()
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		return errors.New("OCR initialization directory changed")
	}
	names, readErr := ocrDir.Readdirnames(-1)
	if readErr != nil || len(names) != 1 || names[0] != "ledger.jsonl" {
		return errors.New("unexpected OCR initialization state")
	}
	content, err := readPrivateAt(ocrDir, "ledger.jsonl", 32*1024*1024)
	if err != nil {
		return errors.New("invalid OCR initialization state")
	}
	var genesis ledgerRecord
	if json.Unmarshal(bytes.TrimSuffix(content, []byte{'\n'}), &genesis) != nil {
		return errors.New("invalid OCR genesis")
	}
	records, head, err := readLedger(content, genesis.LedgerID, work)
	if err != nil || len(records) != 1 {
		return errors.New("invalid OCR initialization state")
	}
	if verifyDirectoryIdentity(work, workDir) != nil || verifyDirectoryIdentity(dir, ocrDir) != nil || lock.verify() != nil {
		return errors.New("OCR initialization directory changed")
	}
	if err = syncPrivateAt(ocrDir, "ledger.jsonl"); err != nil || syncDirectory(ocrDir) != nil {
		return errors.New("cannot sync OCR genesis")
	}
	var checkpointStat unix.Stat_t
	if statErr := unix.Fstatat(int(lock.dir.Fd()), "ledger-checkpoint.json", &checkpointStat, unix.AT_SYMLINK_NOFOLLOW); statErr == nil {
		checkpoint, readErr := readCheckpointAt(lock.dir)
		if readErr != nil || checkpoint.LedgerID != genesis.LedgerID || checkpoint.Sequence != 0 || checkpoint.SHA256 != head {
			return errors.New("invalid OCR initialization checkpoint")
		}
	} else if errors.Is(statErr, unix.ENOENT) {
		if err = writeCheckpointAt(lock.dir, genesis.LedgerID, 0, head); err != nil {
			return err
		}
	} else {
		return errors.New("cannot inspect OCR checkpoint")
	}
	if err = syncPrivateAt(lock.dir, "ledger-checkpoint.json"); err != nil || syncDirectory(lock.dir) != nil {
		return errors.New("cannot sync OCR checkpoint")
	}
	pointer, err := json.Marshal(ledgerPointer{Version: 1, WorkRoot: work, LedgerID: genesis.LedgerID, CreatedAt: genesis.At})
	if err != nil {
		return errors.New("cannot encode pointer")
	}
	if err = lock.verify(); err != nil {
		return err
	}
	if verifyDirectoryIdentity(work, workDir) != nil || verifyDirectoryIdentity(dir, ocrDir) != nil {
		return errors.New("OCR initialization directory changed")
	}
	return publishStateAt(lock.dir, "work-root.json", pointer, false)
}
func openLedger(managed, work string) (*ledger, error) {
	return openLedgerAt(managed, work, time.Now())
}
func openLedgerAt(managed, work string, now time.Time) (*ledger, error) {
	lock, err := lockLedger(managed, false)
	if err != nil {
		return nil, err
	}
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
	if err != nil || !bytes.Equal(encoded, data) || pointer.Version != 1 || pointer.WorkRoot != work || len(pointer.LedgerID) != 32 {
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
	records, head, err := readLedger(content, pointer.LedgerID, work)
	if err != nil || records[0].At != pointer.CreatedAt {
		return fail()
	}
	if _, classifyErr := classifyLedgerEvidence(work, records); classifyErr != nil {
		return fail()
	}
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
	result := &ledger{runID: hex.EncodeToString(random), lock: lock, file: file, id: pointer.LedgerID, pointer: bytes.Clone(data), records: records, head: head, work: work}
	if result.verifyState(head, len(records), checkpoint.SHA256, checkpoint.Sequence) != nil {
		return fail()
	}
	if checkpoint.Sequence < uint64(len(records)-1) {
		if syncFile(file) != nil {
			return fail()
		}
		if lock.verify() != nil {
			return fail()
		}
		if err := writeCheckpointAt(lock.dir, pointer.LedgerID, uint64(len(records)-1), head); err != nil {
			return fail()
		}
	}
	if result.verifyState(head, len(records), head, uint64(len(records)-1)) != nil {
		return fail()
	}
	if cleanManagedTemps(lock) != nil {
		return fail()
	}
	if result.reconcilePublishedEvidence(now) != nil {
		return fail()
	}
	if recoverPageFiles(result, func() time.Time { return now }) != nil {
		return fail()
	}
	if result.recoverUnsent(now) != nil {
		return fail()
	}
	if result.markUncertain(now) != nil {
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

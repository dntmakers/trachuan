package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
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
	Kind                      string       `json:"kind"`
	Protocol                  string       `json:"protocol,omitempty"`
	RunID                     string       `json:"run_id"`
	Sequence                  uint64       `json:"sequence"`
	WorkRoot                  string       `json:"work_root,omitempty"`
	LedgerID                  string       `json:"ledger_id,omitempty"`
	ID                        string       `json:"id,omitempty"`
	Previous                  string       `json:"previous,omitempty"`
	Code                      string       `json:"code,omitempty"`
	Version                   string       `json:"version,omitempty"`
	PDF                       string       `json:"pdf,omitempty"`
	TermsID                   string       `json:"terms_id,omitempty"`
	TermsDigest               string       `json:"terms_digest,omitempty"`
	At                        string       `json:"at,omitempty"`
	Reserved                  int64        `json:"reserved_microusd,omitempty"`
	Units                     int          `json:"units,omitempty"`
	Cost                      int64        `json:"cost_microusd,omitempty"`
	Input                     int64        `json:"input_tokens,omitempty"`
	Output                    int64        `json:"output_tokens,omitempty"`
	Account                   string       `json:"account,omitempty"`
	Bundle                    string       `json:"bundle,omitempty"`
	Page                      int          `json:"page,omitempty"`
	Image                     string       `json:"image_sha256,omitempty"`
	Reading                   string       `json:"reading_sha256,omitempty"`
	Operation                 string       `json:"operation,omitempty"`
	Parent                    string       `json:"parent,omitempty"`
	CheckKey                  string       `json:"check_key,omitempty"`
	InputDigest               string       `json:"input_sha256,omitempty"`
	PreflightID               string       `json:"preflight_id,omitempty"`
	SwitchedAfterSHA256       string       `json:"switched_after_sha256,omitempty"`
	OverrunApproval           string       `json:"overrun_approval_sha256,omitempty"`
	Evidence                  string       `json:"evidence_sha256,omitempty"`
	Failure                   string       `json:"failure,omitempty"`
	Reason                    string       `json:"reason,omitempty"`
	Usage                     *OpenAIUsage `json:"usage,omitempty"`
	RecipeSHA256              string       `json:"recipe_sha256,omitempty"`
	ActivationSHA256          string       `json:"activation_sha256,omitempty"`
	ImageCount                int64        `json:"image_count,omitempty"`
	VisionTextBytes           int64        `json:"vision_text_bytes,omitempty"`
	AdmittedInputTokens       int64        `json:"admitted_input_tokens,omitempty"`
	CreateBodySHA256          string       `json:"create_body_sha256,omitempty"`
	AgentRunID                string       `json:"agent_run_id,omitempty"`
	ModelID                   string       `json:"model_id,omitempty"`
	CorrectionKey             string       `json:"correction_key,omitempty"`
	VisionManifestSHA256      string       `json:"vision_manifest_sha256,omitempty"`
	SourceCheckManifestSHA256 string       `json:"source_check_manifest_sha256,omitempty"`
	CorrectedManifestSHA256   string       `json:"corrected_manifest_sha256,omitempty"`
}
type ledger struct {
	ctx       context.Context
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
	registry  *registry.Registry
}

var flockLedger = unix.Flock

func lockLedger(ctx context.Context, managed string, create bool, work string) (*managedLock, error) {
	if err := checkLedgerWrite(ctx); err != nil {
		return nil, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(managed)
	if err != nil {
		return nil, fmt.Errorf("open OCR managed directory: %w", err)
	}
	var f *os.File
	if create {
		var pointer unix.Stat_t
		if statErr := unix.Fstatat(int(dir.Fd()), "work-root.json", &pointer, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(statErr, unix.ENOENT) {
			_ = dir.Close()
			return nil, errors.New("OCR pointer already exists or cannot be inspected")
		}
		f, err = publishBoundLock(ctx, dir, work)
		if err != nil {
			_ = dir.Close()
			return nil, err
		}
	}
	created := f != nil
	if !created {
		fd, openErr := unix.Openat(int(dir.Fd()), "lock", unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			_ = dir.Close()
			return nil, fmt.Errorf("open OCR lock: %w", openErr)
		}
		f = os.NewFile(uintptr(fd), "OCR lock")
		if err = releaseverify.ValidatePrivateFile(f); err == nil {
			err = waitLedgerLock(ctx, fd)
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			_ = f.Close()
			_ = dir.Close()
			return nil, err
		}
	}
	locked := &managedLock{file: f, dir: dir, path: managed, created: created, started: created}
	if err = locked.verify(); err != nil {
		_ = locked.Close()
		return nil, err
	}
	return locked, nil
}
func waitLedgerLock(ctx context.Context, fd int) error {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := checkLedgerWrite(ctx); err != nil {
			return err
		}
		err := flockLedger(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func canonicalDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("invalid OCR work root: %w", releaseverify.ErrUnsafePath)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return canonicalDirectoryError("OCR work root contains links", err)
	}
	if resolved != path {
		return fmt.Errorf("OCR work root contains links: %w", releaseverify.ErrUnsafePath)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return canonicalDirectoryError("invalid OCR work root", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid OCR work root: %w", releaseverify.ErrUnsafePath)
	}
	checked, err := build.CheckedDirectory(path)
	if err != nil {
		return canonicalDirectoryError("unsafe OCR work root", err)
	}
	if checked != path {
		return fmt.Errorf("unsafe OCR work root: %w", releaseverify.ErrUnsafePath)
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return canonicalDirectoryError("unsafe OCR work root", err)
	}
	if err = dir.Close(); err != nil {
		return canonicalDirectoryError("close OCR work root", err)
	}
	return nil
}

func canonicalDirectoryError(message string, err error) error {
	var errno syscall.Errno
	if errors.Is(err, releaseverify.ErrPrivateIO) || errors.As(err, &errno) {
		return fmt.Errorf("%s: %w: %w", message, releaseverify.ErrPrivateIO, err)
	}
	return fmt.Errorf("%s: %w: %w", message, releaseverify.ErrUnsafePath, err)
}
func (s *ledgerSequence) writeExclusiveAt(dir *os.File, name string, data []byte) error {
	return s.writeExclusiveTracked(dir, name, data, nil)
}
func (s *ledgerSequence) writeExclusiveTracked(dir *os.File, name string, data []byte, created func(*os.File) error) error {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return errors.New("invalid OCR state name")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("cannot create OCR state")
	}
	f := os.NewFile(uintptr(fd), "OCR state")
	defer func() { _ = f.Close() }()
	if created != nil {
		if err = created(f); err != nil {
			return err
		}
	}
	if err = unix.Fchmod(fd, 0600); err != nil {
		return errors.New("cannot set OCR state mode")
	}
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
func initializeLedgerContext(ctx context.Context, managed, work string, now time.Time) error {
	if err := checkLedgerWrite(ctx); err != nil {
		return err
	}
	if err := validateInitState(managed, work); err != nil {
		return err
	}
	lock, err := lockLedger(ctx, managed, true, work)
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
	if lock.started {
		ctx = context.WithoutCancel(ctx)
	}
	if err = checkLedgerWrite(ctx); err != nil {
		return err
	}
	var binding lockBinding
	if lock.created {
		var bindingData []byte
		binding, bindingData, err = readLockBinding(lock)
		if err == nil && binding.WorkRoot == work {
			lock.binding = bytes.Clone(bindingData)
			err = lock.verify()
		} else if err == nil {
			err = errors.New("invalid OCR lock binding")
		}
	} else {
		binding, err = bindInitialization(lock, work)
	}
	if err != nil {
		return err
	}
	var pointerStat unix.Stat_t
	if err = unix.Fstatat(int(lock.dir.Fd()), "work-root.json", &pointerStat, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, unix.ENOENT) {
		return errors.New("OCR pointer already exists or cannot be inspected")
	}
	sequence, err := beginLedgerSequence(ctx, nil)
	if err != nil {
		return err
	}
	if err = sequence.cleanManagedTemps(lock); err != nil {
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
		if err = sequence.prepareInitialLedger(workDir, work, binding.LedgerID, now); err != nil {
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
	records, head, err := readLedger(content, genesis.LedgerID, work, liveApprovalReader(work))
	if err != nil || len(records.records) != 1 || genesis.LedgerID != binding.LedgerID {
		return errors.New("invalid OCR initialization state")
	}
	if verifyDirectoryIdentity(work, workDir) != nil || verifyDirectoryIdentity(dir, ocrDir) != nil || lock.verify() != nil {
		return errors.New("OCR initialization directory changed")
	}
	if err = syncPrivateAt(ocrDir, "ledger.jsonl"); err != nil || syncDirectory(ocrDir) != nil {
		return errors.New("cannot sync OCR genesis")
	}
	if err = syncPrivateAt(ocrDir, "ledger.jsonl"); err != nil {
		return errors.New("cannot flush OCR genesis volume")
	}
	if err = syncDirectory(workDir); err != nil || syncPrivateAt(ocrDir, "ledger.jsonl") != nil {
		return errors.New("cannot sync OCR work root")
	}
	var checkpointStat unix.Stat_t
	if statErr := unix.Fstatat(int(lock.dir.Fd()), "ledger-checkpoint.json", &checkpointStat, unix.AT_SYMLINK_NOFOLLOW); statErr == nil {
		checkpoint, readErr := readCheckpointAt(lock.dir)
		if readErr != nil || checkpoint.LedgerID != genesis.LedgerID || checkpoint.Sequence != 0 || checkpoint.SHA256 != head {
			return errors.New("invalid OCR initialization checkpoint")
		}
	} else if errors.Is(statErr, unix.ENOENT) {
		if err = sequence.writeCheckpointAt(lock.dir, genesis.LedgerID, 0, head); err != nil {
			return err
		}
	} else {
		return errors.New("cannot inspect OCR checkpoint")
	}
	if err = syncPrivateAt(lock.dir, "ledger-checkpoint.json"); err != nil || syncDirectory(lock.dir) != nil {
		return errors.New("cannot sync OCR checkpoint")
	}
	if err = syncPrivateAt(lock.dir, "ledger-checkpoint.json"); err != nil {
		return errors.New("cannot flush OCR checkpoint volume")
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
	return sequence.publishStateAt(lock.dir, "work-root.json", pointer, false)
}

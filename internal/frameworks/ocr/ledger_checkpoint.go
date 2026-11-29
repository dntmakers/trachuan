package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type ledgerCheckpoint struct {
	LedgerID string `json:"ledger_id"`
	Sequence uint64 `json:"sequence"`
	SHA256   string `json:"sha256"`
}

func (s *ledgerSequence) publishState(path string, data []byte, replace bool) error {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return s.publishStateAt(dir, filepath.Base(path), data, replace)
}
func (s *ledgerSequence) publishStateAt(dir *os.File, name string, data []byte, replace bool) error {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return errors.New("invalid OCR state name")
	}
	var err error
	dirfd := int(dir.Fd())
	targetFD, openErr := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if openErr == nil {
		target := os.NewFile(uintptr(targetFD), "OCR state target")
		checkErr := releaseverify.ValidatePrivateFile(target)
		var targetStat unix.Stat_t
		statErr := unix.Fstat(targetFD, &targetStat)
		_ = target.Close()
		if !replace || checkErr != nil || statErr != nil || targetStat.Nlink != 1 {
			return errors.New("invalid OCR state target")
		}
	} else if !errors.Is(openErr, unix.ENOENT) {
		return errors.New("invalid OCR state target")
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return errors.New("cannot generate OCR state name")
	}
	temp := ".ocr-state-" + hex.EncodeToString(random)
	fd, err := unix.Openat(dirfd, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("cannot create OCR state")
	}
	file := os.NewFile(uintptr(fd), "OCR temporary state")
	defer func() { _ = file.Close(); _ = unix.Unlinkat(dirfd, temp, 0) }()
	n, err := file.Write(data)
	if err != nil || n != len(data) {
		return errors.New("cannot write OCR state")
	}
	if err = syncFile(file); err != nil {
		return errors.New("cannot sync OCR state")
	}
	if err = file.Close(); err != nil {
		return errors.New("cannot close OCR state")
	}
	err = renamePublished(dirfd, temp, name, replace)
	if err != nil {
		return errors.New("cannot publish OCR state")
	}
	if err = syncDirectory(dir); err != nil {
		return errors.New("cannot sync OCR state directory")
	}
	if err = syncPrivateAt(dir, name); err != nil {
		return errors.New("cannot flush OCR state volume")
	}
	return nil
}
func (s *ledgerSequence) cleanManagedTemps(lock *managedLock) error {
	fd, err := unix.Openat(int(lock.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("cannot inspect OCR state")
	}
	dir := os.NewFile(uintptr(fd), "OCR managed directory")
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 1000 {
		return errors.New("invalid managed OCR state")
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") {
			if !validHex(strings.TrimPrefix(name, ".ocr-state-"), 32) {
				continue
			}
			if err := s.removePageTemporary(dir, name); err != nil {
				return err
			}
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

func readCheckpoint(managed string) (ledgerCheckpoint, error) {
	dir, err := releaseverify.OpenPrivateDirectory(managed)
	if err != nil {
		return ledgerCheckpoint{}, err
	}
	defer func() { _ = dir.Close() }()
	return readCheckpointAt(dir)
}
func readCheckpointAt(dir *os.File) (ledgerCheckpoint, error) {
	data, err := readPrivateAt(dir, "ledger-checkpoint.json", 65536)
	if err != nil {
		return ledgerCheckpoint{}, err
	}
	var checkpoint ledgerCheckpoint
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&checkpoint) != nil {
		return ledgerCheckpoint{}, errors.New("invalid OCR checkpoint")
	}
	canonical, err := json.Marshal(checkpoint)
	if err != nil || !bytes.Equal(canonical, data) || !validHex(checkpoint.LedgerID, 32) || !validHex(checkpoint.SHA256, 64) {
		return ledgerCheckpoint{}, errors.New("invalid OCR checkpoint")
	}
	return checkpoint, nil
}
func (s *ledgerSequence) writeCheckpointAt(dir *os.File, id string, sequence uint64, head string) error {
	data, err := json.Marshal(ledgerCheckpoint{LedgerID: id, Sequence: sequence, SHA256: head})
	if err != nil {
		return errors.New("invalid OCR checkpoint")
	}
	return s.publishStateAt(dir, "ledger-checkpoint.json", data, true)
}

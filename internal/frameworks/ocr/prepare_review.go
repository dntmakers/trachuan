package ocr

import (
	"bytes"
	"errors"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func publishReviewQueue(l *ledger, bound *boundCheck) error {
	data, err := reviewQueue(bound.binding, bound.result.Findings)
	if err != nil {
		return err
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	path, err := sequence.ensureChildDirectory(filepath.Join(l.work, "ocr"), "review")
	if err != nil {
		return err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	name := bound.binding.CheckManifestSHA256 + ".json"
	var st unix.Stat_t
	err = unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		existing, readErr := readPrivateAt(dir, name, int64(len(data)))
		if readErr != nil || !bytes.Equal(existing, data) {
			return errors.New("review queue differs from existing state")
		}
		return verifyDirectoryIdentity(path, dir)
	}
	if !errors.Is(err, unix.ENOENT) {
		return errors.New("cannot inspect review queue")
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return err
	}
	return sequence.publishStateAt(dir, name, data, false)
}

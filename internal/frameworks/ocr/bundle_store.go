package ocr

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func (s *ledgerSequence) bundleParent(kind, key string) (string, error) {
	if s == nil || s.ledger == nil || s.ledger.lock == nil {
		return "", errors.New("missing OCR lock")
	}
	if _, err := bundleLocation(s.ledger.work, kind, key); err != nil {
		return "", err
	}
	if err := s.ledger.verifyState(s.ledger.head, len(s.ledger.records), s.ledger.head, uint64(len(s.ledger.records)-1)); err != nil {
		return "", err
	}
	return s.ensureChildDirectory(filepath.Join(s.ledger.work, "ocr"), kind)
}

func (s *ledgerSequence) publishBundle(kind, key string, files map[string][]byte) (result error) {
	parent, err := s.bundleParent(kind, key)
	if err != nil {
		return err
	}
	dir, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	if err = cleanBundleStages(dir); err != nil {
		return err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	name := ".bundle-" + hex.EncodeToString(random[:])
	if err = unix.Mkdirat(int(dir.Fd()), name, 0700); err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			result = errors.Join(result, removeBundleStage(dir, name))
		}
	}()
	stagePath := filepath.Join(parent, name)
	stage, err := releaseverify.OpenPrivateDirectory(stagePath)
	if err != nil {
		return err
	}
	defer func() { _ = stage.Close() }()
	for name, data := range files {
		if strings.HasPrefix(name, "images/") {
			base := strings.TrimPrefix(name, "images/")
			page, parseErr := strconv.Atoi(strings.TrimSuffix(base, ".jpg"))
			if kind != "vision" || page < 1 || page > maxPages || parseErr != nil || base != strconv.Itoa(page)+".jpg" {
				return errors.New("invalid bundle member")
			}
			if _, err = s.ensureChildDirectory(stagePath, "images"); err != nil {
				return err
			}
			images, e := releaseverify.OpenPrivateDirectory(filepath.Join(stagePath, "images"))
			if e != nil {
				return e
			}
			e = s.writeExclusiveAt(images, filepath.Base(name), data)
			_ = images.Close()
			if e != nil {
				return e
			}
		} else {
			if name != "manifest.json" && name != "recipe.json" && name != "pages.jsonl" && name != "check.json" {
				return errors.New("invalid bundle member")
			}
			if err = s.writeExclusiveAt(stage, name, data); err != nil {
				return err
			}
		}
	}
	if _, err = readBundleDirectory(stagePath, kind); err != nil {
		return err
	}
	if err = syncDirectory(stage); err != nil {
		return err
	}
	if err = verifyDirectoryIdentity(parent, dir); err != nil {
		return err
	}
	if err = verifyDirectoryIdentity(stagePath, stage); err != nil {
		return err
	}
	if err = s.ledger.lock.verify(); err != nil {
		return err
	}
	if err = renameExclusive(int(dir.Fd()), name, key); err != nil {
		return err
	}
	published = true
	return syncDirectory(dir)
}

func (s *ledgerSequence) retireBundle(kind, key, id string) error {
	if !validHex(id, 32) {
		return errors.New("invalid retirement identity")
	}
	parent, err := s.bundleParent(kind, key)
	if err != nil {
		return err
	}
	retired, err := s.ensureChildDirectory(filepath.Join(s.ledger.work, "ocr"), "retired")
	if err != nil {
		return err
	}
	source, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	target, err := releaseverify.OpenPrivateDirectory(retired)
	if err != nil {
		return err
	}
	defer func() { _ = target.Close() }()
	bundle, err := releaseverify.OpenPrivateDirectory(filepath.Join(parent, key))
	if err != nil {
		return err
	}
	defer func() { _ = bundle.Close() }()
	if err = verifyDirectoryIdentity(filepath.Join(parent, key), bundle); err != nil {
		return err
	}
	if err = s.ledger.lock.verify(); err != nil {
		return err
	}
	if err = renameBundleExclusive(int(source.Fd()), key, int(target.Fd()), id); err != nil {
		return err
	}
	return errors.Join(syncDirectory(source), syncDirectory(target))
}

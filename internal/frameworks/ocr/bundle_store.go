package ocr

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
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
	root, err := releaseverify.OpenPrivateDirectory(filepath.Join(s.ledger.work, "ocr"))
	if err != nil {
		return "", err
	}
	err = sameBundleDevice(s.bundleDevice, s.ledger.file, root)
	_ = root.Close()
	if err != nil {
		return "", err
	}
	return s.ensureChildDirectory(filepath.Join(s.ledger.work, "ocr"), kind)
}

func (s *ledgerSequence) publishBundle(kind, key string, files map[string][]byte) error {
	return s.publishBundleWithStage(kind, key, files, nil)
}

func (s *ledgerSequence) publishBundleWithStage(kind, key string, files map[string][]byte, beforePublish func(string, *os.File) error, sources ...visionPages) (result error) {
	parent, err := s.bundleParent(kind, key)
	if err != nil {
		return err
	}
	return s.publishBundleInParent(parent, kind, key, files, beforePublish, sources...)
}

func (s *ledgerSequence) publishBundleInParent(parent, kind, key string, files map[string][]byte, beforePublish func(string, *os.File) error, sources ...visionPages) error {
	return s.publishBundleInParentExport(parent, kind, key, files, beforePublish, nil, sources...)
}

func (s *ledgerSequence) publishBundleInParentExport(parent, kind, key string, files map[string][]byte, beforePublish func(string, *os.File) error, export *exportStage, sources ...visionPages) error {
	_, err := s.publishBundleRenamed(parent, kind, key, files, beforePublish, export, sources...)
	return err
}

func (s *ledgerSequence) publishBundleRenamed(parent, kind, key string, files map[string][]byte, beforePublish func(string, *os.File) error, export *exportStage, sources ...visionPages) (published bool, result error) {
	dir, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		return published, err
	}
	defer func() { _ = dir.Close() }()
	if err = sameBundleDevice(s.bundleDevice, s.ledger.file, dir); err != nil {
		return published, err
	}
	shape := stageShapeFor(kind)
	if err = cleanBundleStages(dir, s.ledger.file, s.bundleDevice, parent, shape); err != nil {
		return published, err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return published, err
	}
	name := ".bundle-" + hex.EncodeToString(random[:])
	if err = unix.Mkdirat(int(dir.Fd()), name, 0700); err != nil {
		return published, err
	}
	var created unix.Stat_t
	if err = unix.Fstatat(int(dir.Fd()), name, &created, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return published, err
	}
	if created.Mode&unix.S_IFMT != unix.S_IFDIR || created.Uid != uint32(os.Getuid()) {
		return published, errors.New("invalid created bundle stage")
	}
	var stage *os.File
	var snapshot *stageNode
	tracked := &createdStage{entries: make(map[string]createdStageEntry)}
	stageReady := false
	defer func() {
		if !published {
			if stageReady {
				result = errors.Join(result, tracked.remove(dir, parent, name))
			} else {
				result = errors.Join(result, removeEmptyCreatedStage(dir, name, created))
			}
		}
		if stage != nil {
			_ = stage.Close()
		}
	}()
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return published, err
	}
	stage = os.NewFile(uintptr(fd), "OCR bundle stage")
	var opened unix.Stat_t
	if err = unix.Fstat(fd, &opened); err != nil {
		return published, err
	}
	if opened.Dev != created.Dev || opened.Ino != created.Ino {
		return published, errors.New("created bundle stage replaced")
	}
	if err = unix.Fchmod(fd, 0700); err != nil {
		return published, err
	}
	if err = tracked.record("", stage, true); err != nil {
		return published, err
	}
	stageReady = true
	stagePath := filepath.Join(parent, name)
	if err = verifyDirectoryIdentity(stagePath, stage); err != nil {
		return published, err
	}
	if err = sameBundleDevice(s.bundleDevice, s.ledger.file, dir, stage); err != nil {
		return published, err
	}
	for member, data := range files {
		if export != nil && export.references[member].SHA256 != "" {
			continue
		}
		if !shape.files[member] {
			return published, errors.New("invalid bundle member")
		}
		parts := strings.Split(member, "/")
		path := stagePath
		target := stage
		keyPath := ""
		for _, component := range parts[:len(parts)-1] {
			if keyPath != "" {
				keyPath += "/"
			}
			keyPath += component
			next, e := tracked.directory(target, path, component, keyPath)
			if target != stage {
				_ = target.Close()
			}
			if e != nil {
				return published, e
			}
			target = next
			path = filepath.Join(path, component)
			if e = sameBundleDevice(s.bundleDevice, s.ledger.file, target); e != nil {
				_ = target.Close()
				return published, e
			}
		}
		e := s.writeExclusiveTracked(target, parts[len(parts)-1], data, func(f *os.File) error { return tracked.record(member, f, false) })
		if target != stage {
			_ = target.Close()
		}
		if e != nil {
			return published, e
		}
	}
	if export != nil {
		if err = s.writeExportStage(stage, stagePath, tracked, export); err != nil {
			return published, err
		}
	}
	if len(sources) > 1 {
		return published, errors.New("invalid bundle image sources")
	}
	if len(sources) == 1 && sources[0] != nil {
		if kind != "vision" || sources[0].count() < 1 || sources[0].count() > maxPages {
			return published, errors.New("invalid bundle image source")
		}
		images, openErr := tracked.directory(stage, stagePath, "images", "images")
		if openErr != nil {
			return published, openErr
		}
		defer func() { _ = images.Close() }()
		if err = sameBundleDevice(s.bundleDevice, s.ledger.file, images); err != nil {
			return published, err
		}
		for i := 0; i < sources[0].count(); i++ {
			data, release, readErr := sources[0].read(i)
			if readErr != nil {
				return published, readErr
			}
			imageName := strconv.Itoa(i+1) + ".jpg"
			err = s.writeExclusiveTracked(images, imageName, data, func(f *os.File) error { return tracked.record("images/"+imageName, f, false) })
			release()
			if err != nil {
				return published, err
			}
		}
	}
	if err = validateStagedBundle(stagePath, kind, key); err != nil {
		return published, err
	}
	snapshot, err = inspectStageNode(dir, s.ledger.file, s.bundleDevice, name, "", shape)
	if err != nil {
		return published, err
	}
	if snapshot.stat.Dev != created.Dev || snapshot.stat.Ino != created.Ino {
		return published, errors.New("created bundle stage replaced")
	}
	if err = tracked.matches(snapshot, ""); err != nil {
		return published, err
	}
	expected := make(map[string]bool)
	for member := range files {
		expected[member] = true
	}
	switch kind {
	case "agent":
		expected, err = agentExpectedFiles(key, files)
	case "correction":
		expected, err = correctionExpectedFiles(key, files)
	}
	if err != nil {
		return published, err
	}
	if len(sources) == 1 && sources[0] != nil {
		for i := 0; i < sources[0].count(); i++ {
			expected["images/"+strconv.Itoa(i+1)+".jpg"] = true
		}
	}
	if err = snapshot.exact("", expected); err != nil {
		return published, err
	}
	if err = snapshot.sync(dir); err != nil {
		return published, err
	}
	if err = syncDirectory(stage); err != nil {
		return published, err
	}
	if err = verifyDirectoryIdentity(parent, dir); err != nil {
		return published, err
	}
	if err = verifyDirectoryIdentity(stagePath, stage); err != nil {
		return published, err
	}
	if err = s.ledger.lock.verify(); err != nil {
		return published, err
	}
	if err = sameBundleDevice(s.bundleDevice, s.ledger.file, dir, stage); err != nil {
		return published, err
	}
	if beforePublish != nil {
		if err = beforePublish(stagePath, stage); err != nil {
			return published, err
		}
		if err = verifyDirectoryIdentity(stagePath, stage); err != nil {
			return published, err
		}
		if err = verifyDirectoryIdentity(parent, dir); err != nil {
			return published, err
		}
		if err = s.ledger.lock.verify(); err != nil {
			return published, err
		}
	}
	if err = snapshot.verify(dir); err != nil {
		return published, err
	}
	if kind == "agent" || kind == "correction" || kind == "agent-results" || kind == "check" || kind == "correction-results" || kind == "corrected" || kind == "acceptance" {
		if export != nil {
			err = snapshot.verifyExportBytes(dir, "", files, export.references)
		} else {
			err = snapshot.verifyBytes(dir, "", files)
		}
		if err != nil {
			return published, err
		}
	}
	if err = validateStagedBundle(stagePath, kind, key); err != nil {
		return published, err
	}
	if kind == "vision" {
		images, openErr := releaseverify.OpenPrivateDirectory(filepath.Join(stagePath, "images"))
		if openErr != nil {
			return published, openErr
		}
		deviceErr := sameBundleDevice(s.bundleDevice, s.ledger.file, images)
		_ = images.Close()
		if deviceErr != nil {
			return published, deviceErr
		}
	}
	if err = renamePublished(int(dir.Fd()), name, key, false); err != nil {
		return published, err
	}
	published = true
	snapshot.name = key
	destination, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		return published, err
	}
	defer func() { _ = destination.Close() }()
	if err = verifyDirectoryIdentity(parent, dir); err != nil {
		return published, err
	}
	if err = verifyDirectoryIdentity(filepath.Join(parent, key), stage); err != nil {
		return published, err
	}
	if err = snapshot.verify(destination); err != nil {
		return published, err
	}
	if err = verifyDirectoryIdentity(parent, destination); err != nil {
		return published, err
	}
	if err = syncDirectory(dir); err != nil {
		return published, err
	}
	return published, syncFile(s.ledger.file)
}

func (s *ledgerSequence) openRetirableBundle(kind, key string) (*os.File, *os.File, *os.File, error) {
	parent, err := s.bundleParent(kind, key)
	if err != nil {
		return nil, nil, nil, err
	}
	source, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		return nil, nil, nil, err
	}
	bundle, err := releaseverify.OpenPrivateDirectory(filepath.Join(parent, key))
	if err != nil {
		_ = source.Close()
		return nil, nil, nil, err
	}
	retired, err := s.ensureChildDirectory(filepath.Join(s.ledger.work, "ocr"), "retired")
	var target *os.File
	if err == nil {
		target, err = releaseverify.OpenPrivateDirectory(retired)
	}
	if err == nil {
		err = sameBundleDevice(s.bundleDevice, s.ledger.file, source, target, bundle)
	}
	if err == nil {
		err = verifyDirectoryIdentity(retired, target)
	}
	if err == nil {
		err = verifyDirectoryIdentity(parent, source)
	}
	if err == nil {
		err = verifyDirectoryIdentity(filepath.Join(parent, key), bundle)
	}
	if err == nil {
		err = s.ledger.lock.verify()
	}
	if err != nil {
		if target != nil {
			_ = target.Close()
		}
		_ = bundle.Close()
		_ = source.Close()
		return nil, nil, nil, err
	}
	return source, bundle, target, nil
}

func (s *ledgerSequence) retireBundle(kind, key, id string) error {
	if !validHex(id, 32) {
		return errors.New("invalid retirement identity")
	}
	source, bundle, target, err := s.openRetirableBundle(kind, key)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close(); _ = bundle.Close(); _ = target.Close() }()
	if err = renameBundleExclusive(int(source.Fd()), key, int(target.Fd()), id); err != nil {
		return err
	}
	if err = errors.Join(syncDirectory(source), syncDirectory(target)); err != nil {
		return err
	}
	return syncFile(s.ledger.file)
}

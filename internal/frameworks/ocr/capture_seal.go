package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func sealCapture(rows []captureRow, source, ledgerFile *os.File, approvals approvalReader, output *os.File) (map[string]fileReference, error) {
	selections := make([]correctedSelection, len(rows))
	version := 1
	if len(rows) > 0 {
		version = rows[0].SchemaVersion
	}
	for i, r := range rows {
		selections[i] = correctedSelection{SchemaVersion: r.SchemaVersion, Code: r.Code, Version: r.Version, PDFSHA256: r.PDFSHA256, Vision: bundleStatus(r.Vision), Checker: bundleStatus(r.Checker)}
		if c := r.correction; c != nil {
			selections[i].Correction = &bundleCorrection{ManifestSHA256: c.choice.manifestSHA256, SourceCheckManifestSHA256: c.choice.sourceCheckManifestSHA256, CheckManifestSHA256: c.choice.checkManifestSHA256}
		}
	}
	data, err := encodeSelection(selections, version)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]fileReference)
	ocr, err := sealDirectory(output, "ocr", true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ocr.Close() }()
	if err = sealWrite(ocr, "selection.jsonl", bytes.NewReader(data)); err != nil {
		return nil, err
	}
	refs["ocr/selection.jsonl"] = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
	var prefixes []ledgerPrefix
	for _, row := range rows {
		var check checkManifest
		if row.Checker.Status == "verified" {
			var e error
			if row.checkPath != "" {
				if e = verifyDirectoryIdentity(row.checkRoot, source); e == nil {
					check, e = sealResolvedCheck(source, ocr, row.checkRoot, row.checkPath, *row.Checker.ManifestSHA256, refs)
				}
			} else {
				check, e = sealBundle(source, ocr, "check", row.checkKey, *row.Checker.ManifestSHA256, false, refs)
			}
			if e != nil {
				return nil, e
			}
			prefixes = append(prefixes, check.Ledger)
		}
		if row.Vision.Status == "verified" {
			if row.Checker.Status == "verified" && check.VisionManifestSHA256 != *row.Vision.ManifestSHA256 {
				return nil, errors.New("checker and Vision manifest mismatch")
			}
			if _, err = sealBundle(source, ocr, "vision", row.visionKey, *row.Vision.ManifestSHA256, false, refs); err != nil {
				return nil, err
			}
			prefix, e := sealedVisionPrefix(ocr, *row.Vision.ManifestSHA256)
			if e != nil {
				return nil, e
			}
			prefixes = append(prefixes, prefix)
		} else if row.Checker.Status == "verified" {
			if _, err = sealBundle(source, ocr, "vision", row.visionKey, check.VisionManifestSHA256, true, refs); err != nil {
				return nil, err
			}
		}
		if row.correction != nil {
			correction, e := sealCorrection(source, ocr, row, refs)
			if e != nil {
				return nil, e
			}
			prefixes = append(prefixes, correction...)
		}
	}
	if len(prefixes) > 0 {
		if err = sealLedger(source, ledgerFile, approvals, ocr, prefixes, refs); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

func sealDirectory(parent *os.File, name string, create bool) (*os.File, error) {
	if parent == nil || name == "" || name == "." || name == ".." {
		return nil, errors.New("invalid seal directory")
	}
	created := false
	if create {
		err := unix.Mkdirat(int(parent.Fd()), name, 0700)
		if err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, fmt.Errorf("create seal directory: %w", err)
		}
		created = err == nil
		if err := syncDirectory(parent); err != nil {
			return nil, err
		}
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open seal directory: %w", err)
	}
	if created {
		if err = unix.Fchmod(fd, 0700); err != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("set seal directory mode: %w", err)
		}
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if st.Uid != uint32(os.Getuid()) || st.Mode&07777 != 0700 {
		_ = unix.Close(fd)
		return nil, errors.New("invalid seal directory permissions")
	}
	return os.NewFile(uintptr(fd), name), nil
}

func sealWrite(dir *os.File, name string, r io.Reader) (result error) {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return fmt.Errorf("create sealed file: %w", err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { result = errors.Join(result, f.Close()) }()
	if err = unix.Fchmod(fd, 0600); err != nil {
		return err
	}
	if _, err = io.Copy(f, r); err != nil {
		return fmt.Errorf("write sealed file: %w", err)
	}
	if err = syncFile(f); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func sealResolvedCheck(source, output *os.File, root, path, digest string, refs map[string]fileReference) (checkManifest, error) {
	dir, closeAll, err := openResolvedDirectory(source, root, path)
	defer closeAll()
	if err != nil {
		return checkManifest{}, err
	}
	return sealBundleDirectory(dir, output, "check", digest, false, refs)
}

func openResolvedDirectory(source *os.File, root, path string) (*os.File, func(), error) {
	var opened []*os.File
	closeAll := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || filepath.IsAbs(rel) {
		return nil, closeAll, errors.New("invalid resolved bundle path")
	}
	dir := source
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return nil, closeAll, errors.New("invalid resolved bundle path")
		}
		next, e := sealDirectory(dir, part, false)
		if e != nil {
			return nil, closeAll, e
		}
		opened = append(opened, next)
		if e = releaseverify.ValidatePrivateDirectory(next); e != nil {
			return nil, closeAll, e
		}
		dir = next
	}
	return dir, closeAll, nil
}

func sealBundle(source, output *os.File, kind, key, digest string, input bool, refs map[string]fileReference) (checkManifest, error) {
	var check checkManifest
	if !validHex(key, 64) || !validHex(digest, 64) {
		return check, errors.New("invalid sealed bundle identity")
	}
	parent, err := sealDirectory(source, kind, false)
	if err != nil {
		return check, err
	}
	defer func() { _ = parent.Close() }()
	dir, err := sealDirectory(parent, key, false)
	if err != nil {
		return check, err
	}
	defer func() { _ = dir.Close() }()
	return sealBundleDirectory(dir, output, kind, digest, input, refs)
}

func sealBundleDirectory(dir, output *os.File, kind, digest string, input bool, refs map[string]fileReference) (checkManifest, error) {
	var check checkManifest
	manifest, err := readPrivateAt(dir, "manifest.json", 1024*1024)
	if err != nil {
		return check, err
	}
	if hashLine(manifest) != digest {
		return check, errors.New("sealed manifest mismatch")
	}
	members := map[string]fileReference{"manifest.json": {SHA256: digest, Size: int64(len(manifest))}}
	var images []fileReference
	if kind == "check" {
		check, err = decodeCheckManifest(manifest)
		if err != nil {
			return check, err
		}
		members["recipe.json"], members["check.json"] = check.Recipe, check.Evidence
		if check.SchemaVersion >= 2 {
			members["batches.json"] = *check.Batches
		}
	} else {
		var vision visionManifest
		vision, err = decodeVisionManifest(manifest)
		if err != nil {
			return check, err
		}
		if len(vision.Images) > maxPages {
			return check, errors.New("too many images")
		}
		members["pages.jsonl"] = vision.Pages
		if !input {
			members["recipe.json"] = vision.Recipe
		}
		images = vision.Images
	}
	targetKind := kind
	if input {
		targetKind = "check-input"
	}
	targetParent, err := sealDirectory(output, targetKind, true)
	if err != nil {
		return check, err
	}
	defer func() { _ = targetParent.Close() }()
	target, err := sealDirectory(targetParent, digest, true)
	if err != nil {
		return check, err
	}
	defer func() { _ = target.Close() }()
	prefix := "ocr/" + targetKind + "/" + digest + "/"
	for name, ref := range members {
		limit := int64(1024 * 1024)
		if name == "check.json" {
			limit = 16 * 1024 * 1024
		}
		if name == "pages.jsonl" {
			limit = int64(maxPages) * 6_001_024
		}
		if err = sealMember(dir, target, name, prefix+name, ref, limit, refs); err != nil {
			return check, err
		}
	}
	if kind == "check" && check.SchemaVersion >= 2 {
		if err = sealReplies(dir, target, prefix, check.Replies, refs); err != nil {
			return check, err
		}
	}
	if len(images) > 0 {
		srcImages, e := sealDirectory(dir, "images", false)
		if e != nil {
			return check, e
		}
		defer func() { _ = srcImages.Close() }()
		dstImages, e := sealDirectory(target, "images", true)
		if e != nil {
			return check, e
		}
		defer func() { _ = dstImages.Close() }()
		for i, ref := range images {
			name := strconv.Itoa(i+1) + ".jpg"
			if err = sealMember(srcImages, dstImages, name, prefix+"images/"+name, ref, maxPageBytes, refs); err != nil {
				return check, err
			}
		}
	}
	return check, nil
}

func sealMember(source, target *os.File, name, path string, ref fileReference, limit int64, refs map[string]fileReference) error {
	if prior, ok := refs[path]; ok {
		if prior != ref {
			return errors.New("conflicting sealed member")
		}
		return verifyBundleMember(source, name, ref, limit, nil)
	}
	if err := verifyBundleMember(source, name, ref, limit, func(r io.Reader) error { return sealWrite(target, name, r) }); err != nil {
		return fmt.Errorf("seal %s: %w", path, err)
	}
	refs[path] = ref
	return nil
}

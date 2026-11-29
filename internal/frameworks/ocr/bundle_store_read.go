package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type bundleContents struct {
	Manifest    []byte
	Vision      visionManifest
	Check       checkManifest
	Pages       []bundlePage
	InputSHA256 string
}

func bundleLocation(work, kind, key string) (string, error) {
	if (kind != "vision" && kind != "check") || !validHex(key, 64) {
		return "", errors.New("invalid bundle location")
	}
	return filepath.Join(work, "ocr", kind, key), nil
}
func readBundle(work, kind, key string) (bundleContents, error) {
	path, err := bundleLocation(work, kind, key)
	if err != nil {
		return bundleContents{}, err
	}
	return readBundleDirectory(path, kind)
}
func readBundleDirectory(path, kind string) (bundleContents, error) {
	if kind == "vision" {
		result, err := readCheckerInput(path, true)
		if err != nil {
			return result, err
		}
		dir, err := releaseverify.OpenPrivateDirectory(path)
		if err != nil {
			return result, err
		}
		defer func() { _ = dir.Close() }()
		if err = verifyBundleMember(dir, "recipe.json", result.Vision.Recipe, 1024*1024, nil); err != nil {
			return result, err
		}
		if err = bundleEntries(dir, map[string]bool{"manifest.json": true, "recipe.json": true, "pages.jsonl": true, "images": true}); err != nil {
			return result, err
		}
		return result, nil
	}
	var result bundleContents
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return result, err
	}
	defer func() { _ = dir.Close() }()
	result.Manifest, err = readPrivateAt(dir, "manifest.json", 1024*1024)
	if err != nil {
		return result, err
	}
	expected := map[string]bool{"manifest.json": true, "recipe.json": true}
	switch kind {
	case "check":
		result.Check, err = decodeCheckManifest(result.Manifest)
		if err != nil {
			return result, err
		}
		if err = verifyBundleMember(dir, "recipe.json", result.Check.Recipe, 1024*1024, nil); err != nil {
			return result, err
		}
		expected["check.json"] = true
		if err = verifyBundleMember(dir, "check.json", result.Check.Evidence, 16*1024*1024, nil); err != nil {
			return result, err
		}
	default:
		return result, errors.New("invalid bundle kind")
	}
	if err = bundleEntries(dir, expected); err != nil {
		return result, err
	}
	return result, nil
}

func verifyBundleMember(dir *os.File, name string, ref fileReference, limit int64, consume func(io.Reader) error) error {
	if ref.Size < 1 || ref.Size > limit {
		return errors.New("invalid bundle member size")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), "bundle member")
	defer func() { _ = file.Close() }()
	var st unix.Stat_t
	if releaseverify.ValidatePrivateFile(file) != nil || unix.Fstat(fd, &st) != nil || st.Nlink != 1 || st.Size != ref.Size {
		return errors.New("invalid bundle member")
	}
	hash := sha256.New()
	limited := &io.LimitedReader{R: file, N: ref.Size + 1}
	reader := io.TeeReader(limited, hash)
	if consume != nil {
		if err = consume(reader); err != nil {
			return err
		}
	}
	if _, err = io.Copy(io.Discard, reader); err != nil {
		return err
	}
	if limited.N != 1 || hex.EncodeToString(hash.Sum(nil)) != ref.SHA256 {
		return errors.New("bundle member digest mismatch")
	}
	return nil
}
func bundleEntries(dir *os.File, expected map[string]bool) error {
	names, err := dir.Readdirnames(len(expected) + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(names) != len(expected) {
		return errors.New("invalid bundle entries")
	}
	for _, name := range names {
		if !expected[name] {
			return errors.New("unexpected bundle entry")
		}
	}
	return nil
}

func bundlePageLine(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return 0, nil, errors.New("unterminated bundle page")
	}
	return 0, nil, nil
}

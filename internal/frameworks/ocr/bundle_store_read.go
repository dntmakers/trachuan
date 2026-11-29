package ocr

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type bundleContents struct {
	Manifest []byte
	Vision   visionManifest
	Check    checkManifest
	Pages    []bundlePage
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
	case "vision":
		result.Vision, err = decodeVisionManifest(result.Manifest)
		if err != nil {
			return result, err
		}
		v := result.Vision
		if len(v.Images) > maxPages {
			return result, errors.New("too many images")
		}
		if err = verifyBundleMember(dir, "recipe.json", v.Recipe, 1024*1024, nil); err != nil {
			return result, err
		}
		expected["pages.jsonl"], expected["images"] = true, true
		if err = verifyBundleMember(dir, "pages.jsonl", v.Pages, int64(maxPages)*6_001_024, func(r io.Reader) error {
			scanner := bufio.NewScanner(r)
			scanner.Buffer(make([]byte, 4096), 6_001_025)
			scanner.Split(bundlePageLine)
			nonempty := false
			for scanner.Scan() {
				line := scanner.Bytes()
				var row bundlePage
				if !validBundleJSON(line) || json.Unmarshal(line, &row) != nil || len(row.Text) > maxPageTextBytes || row.Page != len(result.Pages)+1 || row.Page > len(v.Images) || row.ImageSHA256 != v.Images[row.Page-1].SHA256 {
					return errors.New("invalid bundle page")
				}
				canonical, e := json.Marshal(row)
				if e != nil || !bytes.Equal(canonical, line) {
					return errors.New("noncanonical bundle page")
				}
				nonempty = nonempty || hasPageReading(row.Text)
				result.Pages = append(result.Pages, row)
			}
			if e := scanner.Err(); e != nil {
				return e
			}
			if len(result.Pages) != len(v.Images) || !nonempty {
				return errors.New("invalid bundle pages")
			}
			return nil
		}); err != nil {
			return result, err
		}
		imageDir, e := releaseverify.OpenPrivateDirectory(filepath.Join(path, "images"))
		if e != nil {
			return result, e
		}
		defer func() { _ = imageDir.Close() }()
		names := map[string]bool{}
		for i, ref := range v.Images {
			name := strconv.Itoa(i+1) + ".jpg"
			names[name] = true
			if e = verifyBundleMember(imageDir, name, ref, maxPageBytes, nil); e != nil {
				return result, e
			}
		}
		if e = bundleEntries(imageDir, names); e != nil {
			return result, e
		}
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
	reader := io.TeeReader(file, hash)
	if consume != nil {
		if err = consume(reader); err != nil {
			return err
		}
	}
	if _, err = io.Copy(io.Discard, reader); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != ref.SHA256 {
		return errors.New("bundle member digest mismatch")
	}
	return nil
}
func bundleEntries(dir *os.File, expected map[string]bool) error {
	names, err := dir.Readdirnames(-1)
	if err != nil {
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

package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

type bundleContents struct {
	Manifest    []byte
	Vision      visionManifest
	Check       checkManifest
	Pages       []bundlePage
	InputSHA256 string
}

func bundleLocation(work, kind, key string) (string, error) {
	if (kind != "vision" && kind != "check" || !validHex(key, 64)) && ((kind != "agent" && kind != "agent-results" && kind != "correction" && kind != "correction-results") || !validHex(key, 32)) {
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
	return readBundleDirectoryWith(path, kind, nil)
}

func readBundleDirectoryWith(path, kind string, sealed *sealedFileReader) (bundleContents, error) {
	if kind == "vision" {
		result, err := readCheckerInputWith(path, true, sealed)
		if err != nil {
			return result, err
		}
		dir, err := releaseverify.OpenPrivateDirectory(path)
		if err != nil {
			return result, err
		}
		defer func() { _ = dir.Close() }()
		if err = verifySourceMember(sealed, dir, path, "recipe.json", result.Vision.Recipe, maxBundleRecipeBytes, nil); err != nil {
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
	result.Manifest, err = readBundleManifest(dir, path, sealed)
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
		_, agentDigest, e := encodeAgentCheckerRecipe()
		if e != nil {
			return result, e
		}
		_, correctedDigest, e := encodeCorrectedCheckRecipe()
		if e != nil {
			return result, e
		}
		if (result.Check.SchemaVersion == 2) != (result.Check.Recipe.SHA256 == agentDigest) || (result.Check.SchemaVersion == 3) != (result.Check.Recipe.SHA256 == correctedDigest) {
			return result, errors.New("checker recipe schema mismatch")
		}
		if err = verifySourceMember(sealed, dir, path, "recipe.json", result.Check.Recipe, maxBundleRecipeBytes, nil); err != nil {
			return result, err
		}
		expected["check.json"] = true
		if err = verifySourceMember(sealed, dir, path, "check.json", result.Check.Evidence, maxCheckEvidenceBytes, nil); err != nil {
			return result, err
		}
		if result.Check.SchemaVersion >= 2 {
			expected["batches.json"], expected["replies"] = true, true
			if err = verifyAgentBundleMembers(sealed, dir, path, result.Check); err != nil {
				return result, err
			}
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
	return verifyBundleMemberAllowEmpty(dir, name, ref, limit, false, consume)
}

func verifyBundleMemberAllowEmpty(dir *os.File, name string, ref fileReference, limit int64, allowEmpty bool, consume func(io.Reader) error) error {
	if ref.Size < 0 || (!allowEmpty && ref.Size == 0) || ref.Size > limit {
		return errors.New("invalid bundle member size")
	}
	file, err := openPrivateAt(dir, name)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	st, err := file.Stat()
	if err != nil {
		return fmt.Errorf("inspect bundle member: %w: %w", releaseverify.ErrPrivateIO, err)
	}
	if st.Size() != ref.Size {
		return errors.New("invalid bundle member")
	}
	return verifyMemberStream(privateBundleReader{file}, ref, consume)
}

func verifyMemberStream(source io.Reader, ref fileReference, consume func(io.Reader) error) error {
	hash := sha256.New()
	limited := &io.LimitedReader{R: source, N: ref.Size + 1}
	reader := io.TeeReader(limited, hash)
	if consume != nil {
		if err := consume(reader); err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return err
	}
	if limited.N != 1 || hex.EncodeToString(hash.Sum(nil)) != ref.SHA256 {
		return errors.New("bundle member digest mismatch")
	}
	return nil
}

type privateBundleReader struct{ io.Reader }

func (r privateBundleReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, fmt.Errorf("read bundle member: %w: %w", releaseverify.ErrPrivateIO, err)
	}
	return n, err
}

func bundleEntries(dir *os.File, expected map[string]bool) error {
	names, err := dir.Readdirnames(len(expected) + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read bundle directory: %w: %w", releaseverify.ErrPrivateIO, err)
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

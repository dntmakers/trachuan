//go:build frameworksproof

package build

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

const maxProofManifestBytes = 8 << 20

func ProofOpenCheckedDir(root string, parts ...string) (*os.File, error) {
	checked, err := checkedDir(root)
	if err != nil {
		return nil, err
	}
	if checked != root {
		return nil, unsafePathError{fmt.Errorf("directory is not its real path")}
	}
	dir, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		return nil, proofCustodyError(err)
	}
	current := root
	for _, part := range parts {
		next, nextPath, stepErr := proofOpenCheckedChild(int(dir.Fd()), current, part)
		_ = dir.Close()
		if stepErr != nil {
			return nil, stepErr
		}
		dir, current = next, nextPath
	}
	return dir, nil
}

func proofOpenCheckedChild(parentFD int, parentPath, part string) (*os.File, string, error) {
	if !validProofSegment(part) {
		return nil, "", unsafePathError{fmt.Errorf("unsafe path segment")}
	}
	current := filepath.Join(parentPath, part)
	if checkedSub, checkErr := checkedDir(current); checkErr != nil {
		return nil, "", checkErr
	} else if checkedSub != current {
		return nil, "", unsafePathError{fmt.Errorf("directory is not its real path")}
	}
	fd, openErr := unix.Openat(parentFD, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if openErr != nil {
		return nil, "", proofOpenError(openErr)
	}
	next := os.NewFile(uintptr(fd), "private directory")
	if valErr := releaseverify.ValidatePrivateDirectory(next); valErr != nil {
		_ = next.Close()
		return nil, "", proofCustodyError(valErr)
	}
	return next, current, nil
}

func ProofValidatePrivateFile(file *os.File) error {
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return proofCustodyError(err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &st); err != nil {
		return err
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return unsafePathError{fmt.Errorf("aliased private file")}
	}
	return nil
}

func proofOpenPrivateFileAt(dirFD int, name string) (*os.File, error) {
	if !validProofSegment(name) {
		return nil, unsafePathError{fmt.Errorf("unsafe relative path")}
	}
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, proofOpenError(err)
	}
	file := os.NewFile(uintptr(fd), "private file")
	if err = ProofValidatePrivateFile(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func ProofOpenPrivateFile(root, rel string) (*os.File, error) {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") || strings.Contains(rel, "\\") {
		return nil, unsafePathError{fmt.Errorf("unsafe relative path")}
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if !validProofSegment(part) {
			return nil, unsafePathError{fmt.Errorf("unsafe relative path")}
		}
	}
	dir, err := ProofOpenCheckedDir(root, parts[:len(parts)-1]...)
	if err != nil {
		return nil, err
	}
	file, err := proofOpenPrivateFileAt(int(dir.Fd()), parts[len(parts)-1])
	_ = dir.Close()
	return file, err
}

func validProofSegment(part string) bool {
	return part != "" && part != "." && part != ".." && !strings.ContainsAny(part, "/\\\x00")
}

func proofCustodyError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errUnsafePath) || errors.Is(err, releaseverify.ErrUnsafePath) {
		return unsafePathError{err}
	}
	return err
}

func proofOpenError(err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EISDIR) {
		return unsafePathError{fmt.Errorf("unsafe private path")}
	}
	return err
}

func proofReadPrivateAt(dirFD int, name string, limit int64) ([]byte, error) {
	file, err := proofOpenPrivateFileAt(dirFD, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var reader io.Reader = file
	if limit >= 0 {
		reader = io.LimitReader(file, limit+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, hide("read private artifact", err)
	}
	if limit >= 0 && int64(len(data)) > limit {
		return nil, fmt.Errorf("artifact exceeds size limit")
	}
	return data, nil
}

func proofHashPrivateAt(dirFD int, name string) (string, int64, error) {
	file, err := proofOpenPrivateFileAt(dirFD, name)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()
	sum := sha256.New()
	size, err := io.Copy(sum, file)
	if err != nil {
		return "", 0, hide("hash private artifact", err)
	}
	return fmt.Sprintf("%x", sum.Sum(nil)), size, nil
}

func checkExactStepManifest(step string, raw []byte, m manifest) error {
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return fmt.Errorf("invalid step manifest")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(canonical, &fields) != nil {
		return fmt.Errorf("invalid step manifest")
	}
	for _, required := range []string{"recipe", "inputs", "outputs"} {
		if _, ok := fields[required]; !ok {
			return fmt.Errorf("invalid step manifest")
		}
	}
	for key := range fields {
		switch key {
		case "recipe", "inputs", "outputs":
		case "law_releases":
			if step != "snapshot" {
				return fmt.Errorf("invalid step manifest")
			}
		default:
			return fmt.Errorf("invalid step manifest")
		}
	}
	if !exactjson.MatchesJSON(fields["inputs"], m.Inputs) || !exactjson.MatchesJSON(fields["outputs"], m.Outputs) {
		return fmt.Errorf("invalid step manifest")
	}
	return nil
}

func loadCustodyTree(base, step string, manifestRaw []byte, outputs map[string]string, retain func(string) bool, limit func(string) int64) (map[string][]byte, map[string]string, map[string]bool, map[string]int64, error) {
	files := map[string][]byte{}
	hashes := map[string]string{}
	loaded := map[string]bool{}
	sizes := map[string]int64{}
	seen := map[string]bool{}
	seenManifest := false
	rootDir, err := ProofOpenCheckedDir(base, step)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	var walk func(dir *os.File, dirPath string, relPrefix string) error
	walk = func(dir *os.File, dirPath string, relPrefix string) error {
		defer func() { _ = dir.Close() }()
		entries, readErr := dir.ReadDir(-1)
		if readErr != nil {
			return hide("read private directory", readErr)
		}
		dirFD := int(dir.Fd())
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return unsafePathError{fmt.Errorf("artifact tree contains symlink")}
			}
			relFromStep := entry.Name()
			if relPrefix != "" {
				relFromStep = relPrefix + "/" + entry.Name()
			}
			if entry.IsDir() {
				childDir, childPath, childErr := proofOpenCheckedChild(dirFD, dirPath, entry.Name())
				if childErr != nil {
					return childErr
				}
				if walkErr := walk(childDir, childPath, relFromStep); walkErr != nil {
					return walkErr
				}
				continue
			}
			if !entry.Type().IsRegular() {
				return unsafePathError{fmt.Errorf("artifact is not a regular file")}
			}
			expected, inOutputs := outputs[relFromStep]
			if !inOutputs {
				if relPrefix != "" || seenManifest {
					return fmt.Errorf("output validation failed")
				}
				gotManifest, readManErr := proofReadPrivateAt(dirFD, entry.Name(), maxProofManifestBytes)
				if readManErr != nil {
					return readManErr
				}
				if !bytes.Equal(gotManifest, manifestRaw) {
					return fmt.Errorf("output validation failed")
				}
				seenManifest = true
				continue
			}
			if retain(relFromStep) {
				maxLen := int64(-1)
				if limit != nil {
					maxLen = limit(relFromStep)
				}
				data, readFileErr := proofReadPrivateAt(dirFD, entry.Name(), maxLen)
				if readFileErr != nil {
					return readFileErr
				}
				if digest(data) != expected {
					return fmt.Errorf("snapshot input changed")
				}
				if data == nil {
					data = []byte{}
				}
				files[relFromStep] = data
				loaded[relFromStep] = true
				sizes[relFromStep] = int64(len(data))
			} else {
				actual, size, hashErr := proofHashPrivateAt(dirFD, entry.Name())
				if hashErr != nil {
					return hashErr
				}
				if actual != expected {
					return fmt.Errorf("snapshot input changed")
				}
				hashes[relFromStep] = actual
				sizes[relFromStep] = size
			}
			seen[relFromStep] = true
		}
		return nil
	}
	if err = walk(rootDir, filepath.Join(base, step), ""); err != nil {
		return nil, nil, nil, nil, err
	}
	if !seenManifest || len(seen) != len(outputs) {
		return nil, nil, nil, nil, fmt.Errorf("output validation failed")
	}
	return files, hashes, loaded, sizes, nil
}

func loadCustodySnapshot(base string, table parse.Table, manifestRaw []byte) (*snapshotParseInputs, error) {
	const step = "snapshot"
	m, err := decodeSnapshotManifest(manifestRaw)
	if err != nil {
		return nil, err
	}
	if err = checkExactStepManifest(step, manifestRaw, m); err != nil {
		return nil, err
	}
	files, hashes, loaded, _, err := loadCustodyTree(
		base,
		step,
		manifestRaw,
		m.Outputs,
		func(name string) bool { return !strings.HasPrefix(name, "ocr/") },
		privateInputLimit,
	)
	if err != nil {
		return nil, err
	}
	for _, opt := range optionalSnapshotInputs(m.Recipe.Version) {
		if _, exists := m.Outputs[opt]; !exists {
			loaded[opt] = true
		}
	}
	for _, opt := range []string{previousGoldenInput, runModeFile} {
		if _, exists := m.Outputs[opt]; !exists {
			loaded[opt] = true
		}
	}
	regData, ok := files["sources/frameworks.yaml"]
	if !ok {
		return nil, fmt.Errorf("snapshot input missing")
	}
	reg, err := parseSnapshotRegistry(regData, table, steprecipe.OCRSelection(m.Recipe.Version) != 0)
	if err != nil {
		return nil, hide("validate registry", err)
	}
	frozen := &snapshotParseInputs{
		dir:          filepath.Join(base, step),
		manifestHash: digest(manifestRaw),
		manifestData: append([]byte(nil), manifestRaw...),
		outputs:      m.Outputs,
		manifest:     m,
		files:        files,
		hashes:       hashes,
		loaded:       loaded,
		registry:     reg,
		sources:      map[string][]byte{},
	}
	if err = frozen.loadParseInputs(); err != nil {
		return nil, err
	}
	return frozen, nil
}

func cloneSnapshotInputs(src *snapshotParseInputs) *snapshotParseInputs {
	cp := *src
	cp.files = make(map[string][]byte, len(src.files))
	for k, v := range src.files {
		cp.files[k] = v
	}
	cp.hashes = make(map[string]string, len(src.hashes))
	for k, v := range src.hashes {
		cp.hashes[k] = v
	}
	cp.loaded = make(map[string]bool, len(src.loaded))
	for k, v := range src.loaded {
		cp.loaded[k] = v
	}
	return &cp
}

func loadCustodyStep(base, step string, state *runState, manifestRaw []byte) (map[string]int64, error) {
	f, err := state.captureBytes(base, step, manifestRaw)
	if err != nil {
		return nil, err
	}
	if err = checkExactStepManifest(step, manifestRaw, f.manifest); err != nil {
		return nil, err
	}
	files, hashes, loaded, sizes, err := loadCustodyTree(
		base,
		step,
		manifestRaw,
		f.manifest.Outputs,
		func(name string) bool { return retainedStepArtifact(step, name) },
		nil,
	)
	if err != nil {
		return nil, err
	}
	f.data.files = files
	f.data.hashes = hashes
	f.data.loaded = loaded
	return sizes, nil
}

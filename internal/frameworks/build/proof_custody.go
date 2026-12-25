//go:build frameworksproof

package build

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

const (
	maxProofMarkerBytes   = 64
	maxProofManifestBytes = 8 << 20
	maxProofRegistryBytes = 16 << 20
	maxProofConsumedBytes = 64 << 20
	maxProofSourceBytes   = 128 << 20
	maxProofVectorsBytes  = 256 << 20
)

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

func proofReadPrivateAt(dirFD int, name string, exactSize, maxSize int64) ([]byte, error) {
	if maxSize < 0 {
		return nil, fmt.Errorf("artifact size limit required")
	}
	file, err := proofOpenPrivateFileAt(dirFD, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var st unix.Stat_t
	if err = unix.Fstat(int(file.Fd()), &st); err != nil {
		return nil, hide("inspect private artifact", err)
	}
	if exactSize >= 0 && st.Size != exactSize {
		return nil, fmt.Errorf("artifact size mismatch")
	}
	if st.Size > maxSize {
		return nil, fmt.Errorf("artifact exceeds size limit")
	}
	bound := maxSize
	if exactSize >= 0 && exactSize < bound {
		bound = exactSize
	}
	data, err := io.ReadAll(io.LimitReader(file, bound+1))
	if err != nil {
		return nil, hide("read private artifact", err)
	}
	if int64(len(data)) > bound {
		return nil, fmt.Errorf("artifact exceeds size limit")
	}
	if exactSize >= 0 && int64(len(data)) != exactSize {
		return nil, fmt.Errorf("artifact size mismatch")
	}
	return data, nil
}

func proofHashPrivateAt(dirFD int, name string, exactSize, maxSize int64) (string, int64, error) {
	if exactSize < 0 && maxSize < 0 {
		return "", 0, fmt.Errorf("artifact size bound required")
	}
	file, err := proofOpenPrivateFileAt(dirFD, name)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()
	var st unix.Stat_t
	if err = unix.Fstat(int(file.Fd()), &st); err != nil {
		return "", 0, hide("inspect private artifact", err)
	}
	if exactSize >= 0 && st.Size != exactSize {
		return "", 0, fmt.Errorf("artifact size mismatch")
	}
	if maxSize >= 0 && st.Size > maxSize {
		return "", 0, fmt.Errorf("artifact exceeds size limit")
	}
	bound := maxSize
	if exactSize >= 0 && (bound < 0 || exactSize < bound) {
		bound = exactSize
	}
	var reader io.Reader = file
	if bound >= 0 {
		reader = io.LimitReader(file, bound+1)
	}
	sum := sha256.New()
	size, err := io.Copy(sum, reader)
	if err != nil {
		return "", 0, hide("hash private artifact", err)
	}
	if bound >= 0 && size > bound {
		return "", 0, fmt.Errorf("artifact exceeds size limit")
	}
	if exactSize >= 0 && size != exactSize {
		return "", 0, fmt.Errorf("artifact size mismatch")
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

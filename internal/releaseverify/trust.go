package releaseverify

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

//go:embed deploy-policy.json
var embeddedPolicy []byte

//go:embed cosign-checksums.json
var embeddedChecksums []byte

func stageCosign(path, destination string) error {
	var pins struct {
		Version   string            `json:"version"`
		Checksums map[string]string `json:"checksums"`
	}
	if err := json.Unmarshal(embeddedChecksums, &pins); err != nil {
		return errors.New("invalid cosign pins")
	}
	var p struct {
		Trust string `json:"sigstore_trust_root"`
	}
	if err := json.Unmarshal(embeddedPolicy, &p); err != nil || p.Trust != "cosign-"+pins.Version {
		return errors.New("cosign version mismatch")
	}
	pin, ok := pins.Checksums[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok {
		return errors.New("unsupported cosign platform")
	}
	return stagePinned(path, destination, pin)
}
func stagePinned(path, destination, pin string) error {
	source, err := openExecutable(path)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return errors.New("cannot stage cosign")
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(output, h), source)
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		return errors.New("cannot stage cosign")
	}
	if hex.EncodeToString(h.Sum(nil)) != pin {
		return errors.New("cosign checksum mismatch")
	}
	return nil
}
func openExecutable(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errors.New("invalid executable path")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot inspect executable path")
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, part := range parts {
		sticky, ancestorErr := checkAncestor(fd)
		if ancestorErr != nil {
			_ = unix.Close(fd)
			return nil, errors.New("unsafe executable ancestor")
		}
		var st unix.Stat_t
		err = unix.Fstatat(fd, ".git", &st, unix.AT_SYMLINK_NOFOLLOW)
		if err == nil || !errors.Is(err, unix.ENOENT) {
			_ = unix.Close(fd)
			return nil, errors.New("executable path is in or near a worktree")
		}
		flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		}
		next, openErr := unix.Openat(fd, part, flags, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("cannot open executable path")
		}
		if sticky {
			var child unix.Stat_t
			if err = unix.Fstat(next, &child); err != nil || checkStickyChild(true, child.Uid, uint32(os.Getuid())) != nil {
				_ = unix.Close(next)
				return nil, errors.New("unsafe executable ancestor")
			}
		}
		fd = next
	}
	f := os.NewFile(uintptr(fd), "executable")
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || executableMode(st.Uid, uint32(st.Mode), uint32(os.Getuid())) != nil || denyOnlyACL(fd) != nil {
		_ = f.Close()
		return nil, errors.New("unsafe executable")
	}
	return f, nil
}
func executableMode(owner, mode, current uint32) error {
	if (owner != 0 && owner != current) || mode&unix.S_IFMT != unix.S_IFREG || mode&0111 == 0 || mode&0022 != 0 {
		return errors.New("unsafe executable")
	}
	return nil
}

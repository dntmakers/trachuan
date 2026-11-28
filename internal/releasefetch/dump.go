package releasefetch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
)

func copyDump(dst io.Writer, src io.Reader, size int64, digest string) error {
	if size <= 0 || size > 16*1024*1024*1024 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(digest) {
		return errors.New("invalid signed dump metadata")
	}
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(dst, hash), src, size); err != nil {
		return errors.New("dump is truncated or unreadable")
	}
	var extra [1]byte
	n, err := src.Read(extra[:])
	if n != 0 || err != io.EOF {
		return errors.New("dump is oversized or unreadable")
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("dump digest mismatch")
	}
	return nil
}

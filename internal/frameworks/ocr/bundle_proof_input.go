package ocr

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"io"
)

type bundleInputHasher struct {
	hash hash.Hash
}

func newBundleInputHasher(count int) *bundleInputHasher {
	h := &bundleInputHasher{hash: sha256.New()}
	h.writeLength(uint64(count))
	return h
}

func (h *bundleInputHasher) writeLength(size uint64) {
	var data [8]byte
	binary.BigEndian.PutUint64(data[:], size)
	_, _ = h.hash.Write(data[:])
}

func (h *bundleInputHasher) writeImage(size int64, source io.Reader) error {
	h.writeLength(uint64(size))
	_, err := io.Copy(h.hash, source)
	return err
}

func (h *bundleInputHasher) writeText(text string) {
	h.writeLength(uint64(len(text)))
	_, _ = io.WriteString(h.hash, text)
}

func (h *bundleInputHasher) digest() string { return hex.EncodeToString(h.hash.Sum(nil)) }

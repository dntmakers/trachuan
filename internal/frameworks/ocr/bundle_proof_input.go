package ocr

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func proofInputDigest(work, key string, vision bundleContents) (string, error) {
	if len(vision.Pages) == 0 || len(vision.Pages) != len(vision.Vision.Images) || len(vision.Pages) > maxPages {
		return "", errors.New("invalid checker input")
	}
	path, err := bundleLocation(work, "vision", key)
	if err != nil {
		return "", err
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(path, "images"))
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	h := sha256.New()
	var number [8]byte
	writeLength := func(n uint64) { binary.BigEndian.PutUint64(number[:], n); _, _ = h.Write(number[:]) }
	writeLength(uint64(len(vision.Pages)))
	for i, row := range vision.Pages {
		ref := vision.Vision.Images[i]
		if row.Page != i+1 || row.ImageSHA256 != ref.SHA256 || len(row.Text) > maxPageTextBytes {
			return "", errors.New("invalid checker input page")
		}
		writeLength(uint64(ref.Size))
		if err = verifyBundleMember(dir, strconv.Itoa(i+1)+".jpg", ref, maxPageBytes, func(r io.Reader) error { _, e := io.Copy(h, r); return e }); err != nil {
			return "", err
		}
		writeLength(uint64(len(row.Text)))
		_, _ = io.WriteString(h, row.Text)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

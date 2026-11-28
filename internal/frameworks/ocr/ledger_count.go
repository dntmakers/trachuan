package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type countReceipt struct {
	ledgerID  string
	code      string
	version   string
	pdf       string
	pagesHash [32]byte
	checkKey  string
	tokens    int64
}

func hashReceipt(receipt countReceipt) string { return hex.EncodeToString(receipt.pagesHash[:]) }

func clonePages(pages []Page) []Page {
	copyPages := make([]Page, len(pages))
	for i, page := range pages {
		copyPages[i] = Page{Image: bytes.Clone(page.Image), Text: page.Text}
	}
	return copyPages
}

func makeCountReceipt(l *ledger, cap registry.OCRCap, pages []Page, key checkerKey, tokens int64) (countReceipt, error) {
	if l == nil || l.failed || tokens <= 0 || tokens > 968_000 || len(pages) == 0 || len(pages) > maxPages {
		return countReceipt{}, errors.New("invalid checker count")
	}
	keyDigest, err := key.digest()
	if err != nil {
		return countReceipt{}, err
	}
	digest, err := pageSetHash(pages)
	if err != nil {
		return countReceipt{}, err
	}
	return countReceipt{ledgerID: l.id, code: cap.Code, version: cap.Version, pdf: cap.SourceSHA256, pagesHash: digest, checkKey: keyDigest, tokens: tokens}, nil
}

func pageSetHash(pages []Page) ([32]byte, error) {
	if len(pages) == 0 || len(pages) > maxPages {
		return [32]byte{}, errors.New("invalid checker pages")
	}
	h := sha256.New()
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(pages)))
	_, _ = h.Write(length[:])
	total := 0
	for _, page := range pages {
		if len(page.Image) == 0 || len(page.Image) > maxPageBytes || len(page.Text) > maxCheckerWireBytes || !utf8.ValidString(page.Text) {
			return [32]byte{}, errors.New("invalid checker page")
		}
		total += len(page.Image) + len(page.Text)
		if total > maxCheckerWireBytes {
			return [32]byte{}, errors.New("checker request exceeds limit")
		}
		binary.BigEndian.PutUint64(length[:], uint64(len(page.Image)))
		_, _ = h.Write(length[:])
		_, _ = h.Write(page.Image)
		binary.BigEndian.PutUint64(length[:], uint64(len(page.Text)))
		_, _ = h.Write(length[:])
		_, _ = h.Write([]byte(page.Text))
	}
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest, nil
}

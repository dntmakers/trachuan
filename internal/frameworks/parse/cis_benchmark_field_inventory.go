package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
)

func cisPinnedDigest(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
}

func (f cisText) validateFieldPin() error {
	if f.fieldSHA != "" && (!cisPinnedDigest(f.fieldSHA) || f.azure || f.database) {
		return fmt.Errorf("invalid benchmark field inventory")
	}
	return nil
}

func cisFieldMask(h cisBodyHeading) (uint32, bool) {
	fields := cisFields()
	mask, next := uint32(0), 0
	for _, l := range h.lines {
		if l.kind != cisLabel {
			continue
		}
		for next < len(fields) && fields[next].label != l.label {
			next++
		}
		if !h.Profile || next == len(fields) {
			return 0, false
		}
		mask |= 1 << next
		next++
	}
	return mask, true
}

func cisFieldInventory(headings []cisBodyHeading, expected string) bool {
	sum := sha256.New()
	omitted := false
	for ordinal, h := range headings {
		mask, ok := cisFieldMask(h)
		if !ok || uint64(ordinal) > math.MaxUint32 {
			return false
		}
		for i, field := range cisFields() {
			if h.Profile && !field.optional && mask&(1<<i) == 0 {
				omitted = true
			}
		}
		var buf [8]byte
		binary.BigEndian.PutUint32(buf[:4], uint32(ordinal))
		binary.BigEndian.PutUint32(buf[4:], mask)
		_, _ = sum.Write(buf[:])
	}
	return omitted && hex.EncodeToString(sum.Sum(nil)) == expected
}

package taxonomy

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

func Version(mapping, custom, overrides []byte) string {
	return hashLengths(mapping, custom, overrides)
}

func TreeVersion(mapping, custom []byte) string {
	if len(mapping) == 0 {
		return ""
	}
	return hashLengths(mapping, custom)
}

func OverridesHash(mapping, overrides []byte) string {
	if len(mapping) == 0 {
		return ""
	}
	hash := sha256.Sum256(overrides)
	return hex.EncodeToString(hash[:])
}

func hashLengths(inputs ...[]byte) string {
	h := sha256.New()
	for _, b := range inputs {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(b)))
		_, _ = h.Write(size[:])
		_, _ = h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

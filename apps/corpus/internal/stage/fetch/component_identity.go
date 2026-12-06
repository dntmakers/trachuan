package fetch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/releasechanges"
)

func appendixIdentity(anchor, fileHash, text string) ([]byte, string, error) {
	data, err := json.Marshal(map[string]string{"anchor": anchor, "file_sha256": fileHash, "text": text})
	if err != nil {
		return nil, "", err
	}
	canonical, err := releasechanges.CanonicalPayload(data)
	if err != nil {
		return nil, "", err
	}
	encoded := []byte(canonical)
	return encoded, fmt.Sprintf("tx:%x", sha256.Sum256(encoded)), nil
}

package embedding

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func StageRecipeHash(expected Recipe) string {
	v := struct {
		Version        int    `json:"version"`
		Document       Recipe `json:"document"`
		DocumentHash   string `json:"document_hash"`
		Input          string `json:"input"`
		BatchTexts     int    `json:"batch_texts"`
		BodyBytes      int    `json:"body_bytes"`
		ArtifactFormat int    `json:"artifact_format"`
	}{1, expected, expected.Hash(), `strip(context_prefix)+"\n"+strip(content)`, 16, 1048576, 1}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	sum := sha256.Sum256(append([]byte("embed\x00dense/1\x00"), bytes.TrimSuffix(b.Bytes(), []byte("\n"))...))
	return hex.EncodeToString(sum[:])
}

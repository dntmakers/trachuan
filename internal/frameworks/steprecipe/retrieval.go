package steprecipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type Retrieval struct {
	Version      int                 `json:"version"`
	Status       string              `json:"status"`
	DenseDepth   int                 `json:"dense_depth"`
	LexicalDepth int                 `json:"lexical_depth"`
	RRF          retrieval.RRFRecipe `json:"rrf"`
	Abstention   struct {
		Statistic         string   `json:"statistic"`
		Threshold         *float64 `json:"threshold"`
		Status            string   `json:"status"`
		CalibrationSHA256 string   `json:"calibration_sha256,omitempty"`
	} `json:"abstention"`
	Source struct {
		Release           string `json:"release"`
		RecipeVersion     int    `json:"recipe_version"`
		CalibrationSHA256 string `json:"calibration_sha256"`
	} `json:"source"`
}

func SupportsRetrieval(version int) bool { return version == 2 || version == 3 }

func CalibrationHash(r Retrieval, dense retrieval.DenseRecipe, lex lexical.Recipe) string {
	r.Status, r.Abstention.Status = "", ""
	r.Abstention.Threshold, r.Abstention.CalibrationSHA256 = nil, ""
	encoded, err := json.Marshal(struct {
		Retrieval Retrieval             `json:"retrieval"`
		Dense     retrieval.DenseRecipe `json:"dense"`
		Lexical   lexical.Recipe        `json:"lexical"`
	}{r, dense, lex})
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(encoded)
	return hex.EncodeToString(hash[:])
}

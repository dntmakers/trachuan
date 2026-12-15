package serve

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"

	"danny.vn/trachuan/internal/retrieval"
)

type recipe struct {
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

const retrievalRecipeVersion = 2

func SupportedRetrievalRecipeVersions() []int { return []int{retrievalRecipeVersion} }

func decodeRecipe(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return ErrUnavailable
	}
	return nil
}

func (r recipe) validate() error {
	law := retrieval.Recipe3()
	if r.Version != retrievalRecipeVersion || r.DenseDepth != law.DenseDepth || r.LexicalDepth != law.LexicalDepth || r.RRF != law.RRF || r.Abstention.Statistic != "first-hit-best-permitted-cosine" || r.Abstention.Threshold == nil || r.Source.Release == "" || r.Source.RecipeVersion != 3 {
		return ErrUnavailable
	}
	switch r.Status {
	case "placeholder":
		if r.Abstention.Status != "bootstrap-from-law" || r.Abstention.CalibrationSHA256 != "" {
			return ErrUnavailable
		}
	case "measured":
		hash, err := hex.DecodeString(r.Abstention.CalibrationSHA256)
		if r.Abstention.Status != "measured" || err != nil || len(hash) != 32 {
			return ErrUnavailable
		}
	default:
		return ErrUnavailable
	}
	hash, err := hex.DecodeString(r.Source.CalibrationSHA256)
	if err != nil || len(hash) != 32 {
		return ErrUnavailable
	}
	if threshold := *r.Abstention.Threshold; !finite(threshold) || threshold < -1 || threshold > 2 {
		return ErrUnavailable
	}
	return nil
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

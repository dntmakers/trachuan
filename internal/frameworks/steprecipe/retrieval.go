package steprecipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type Retrieval = retrievalWire[*float64]

type retrievalWire[T any] struct {
	Version      int                 `json:"version"`
	Status       string              `json:"status"`
	DenseDepth   int                 `json:"dense_depth"`
	LexicalDepth int                 `json:"lexical_depth"`
	RRF          retrieval.RRFRecipe `json:"rrf"`
	Abstention   struct {
		Statistic         string   `json:"statistic"`
		Threshold         *float64 `json:"threshold"`
		EntitledThreshold T        `json:"entitled_threshold,omitempty"`
		Status            string   `json:"status"`
		CalibrationSHA256 string   `json:"calibration_sha256,omitempty"`
	} `json:"abstention"`
	Source struct {
		Release           string `json:"release"`
		RecipeVersion     int    `json:"recipe_version"`
		CalibrationSHA256 string `json:"calibration_sha256"`
	} `json:"source"`
	Families [][2]string `json:"families,omitempty"`
}

func SupportedRetrievalVersions() []int { return []int{2, 4} }

func SupportsRetrieval(version int) bool {
	return slices.Contains(SupportedRetrievalVersions(), version)
}

func CalibrationHash(r Retrieval, dense retrieval.DenseRecipe, lex lexical.Recipe) string {
	return calibrationHash(r, dense, lex, "public")
}

func EntitledCalibrationHash(r Retrieval, dense retrieval.DenseRecipe, lex lexical.Recipe) string {
	if r.Version != 4 {
		return ""
	}
	return calibrationHash(r, dense, lex, "entitled")
}

func calibrationHash(r Retrieval, dense retrieval.DenseRecipe, lex lexical.Recipe, path string) string {
	draft := retrievalWire[json.RawMessage]{Version: r.Version, DenseDepth: r.DenseDepth, LexicalDepth: r.LexicalDepth, RRF: r.RRF, Source: r.Source, Families: r.Families}
	draft.Abstention.Statistic = r.Abstention.Statistic
	switch r.Version {
	case 2:
		if r.Families != nil || r.Abstention.EntitledThreshold != nil {
			return ""
		}
	case 4:
		draft.Abstention.EntitledThreshold = json.RawMessage("null")
	default:
		return ""
	}
	encoded, err := json.Marshal(struct {
		Retrieval retrievalWire[json.RawMessage] `json:"retrieval"`
		Dense     retrieval.DenseRecipe          `json:"dense"`
		Lexical   lexical.Recipe                 `json:"lexical"`
	}{draft, dense, lex})
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(encoded)
	if r.Version == 4 {
		hash = sha256.Sum256(append([]byte(path+"\x00"), hash[:]...))
	}
	return hex.EncodeToString(hash[:])
}

func DecodeRetrieval(raw []byte) (Retrieval, error) {
	var r Retrieval
	canonical, err := CanonicalJSON(raw)
	if err != nil || json.Unmarshal(canonical, &r) != nil || !ValidRetrieval(r) || !closedRetrieval(canonical, r) {
		return Retrieval{}, fmt.Errorf("invalid retrieval recipe")
	}
	return r, nil
}

func closedRetrieval(raw []byte, r Retrieval) bool {
	var root, rrf, abstention, source map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil || json.Unmarshal(root["rrf"], &rrf) != nil || json.Unmarshal(root["abstention"], &abstention) != nil || json.Unmarshal(root["source"], &source) != nil {
		return false
	}
	if !requiredStruct(root, r) || !requiredStruct(rrf, r.RRF) || !requiredStruct(abstention, r.Abstention) || !requiredStruct(source, r.Source) || len(rrf) != 4 || len(source) != 3 {
		return false
	}
	for key, weight := range map[string]float64{"dense_weight": r.RRF.DenseWeight, "lexical_weight": r.RRF.LexicalWeight, "routed_lexical_weight": r.RRF.RoutedLexicalWeight} {
		value, ok := new(big.Rat).SetString(string(rrf[key]))
		if !ok || value.Cmp(new(big.Rat).SetFloat64(weight)) != 0 {
			return false
		}
	}
	for _, key := range []string{"threshold", "entitled_threshold"} {
		if rawThreshold, exists := abstention[key]; exists {
			value, ok := new(big.Rat).SetString(string(rawThreshold))
			if !ok || value.Cmp(big.NewRat(-1, 1)) < 0 || value.Cmp(big.NewRat(2, 1)) > 0 {
				return false
			}
		}
	}
	keys, akeys := 7, 3
	if r.Status == "measured" {
		if !required(abstention, "calibration_sha256") {
			return false
		}
		akeys++
	}
	if r.Version == 4 {
		if !required(abstention, "entitled_threshold") {
			return false
		}
		var families [][]string
		if json.Unmarshal(root["families"], &families) != nil {
			return false
		}
		for _, pair := range families {
			if len(pair) != 2 {
				return false
			}
		}
		keys++
		akeys++
	}
	return len(root) == keys && len(abstention) == akeys
}

func ValidRetrieval(r Retrieval) bool {
	law := retrieval.Recipe3()
	if r.DenseDepth != law.DenseDepth || r.LexicalDepth != law.LexicalDepth || r.RRF != law.RRF || r.Abstention.Statistic != "first-hit-best-permitted-cosine" || !validThreshold(r.Abstention.Threshold) || r.Source.Release == "" || r.Source.RecipeVersion != 3 || !retrievalDigest(r.Source.CalibrationSHA256) {
		return false
	}
	switch r.Version {
	case 2:
		if r.Families != nil || r.Abstention.EntitledThreshold != nil {
			return false
		}
	case 4:
		if len(r.Families) == 0 || !validThreshold(r.Abstention.EntitledThreshold) {
			return false
		}
		validator := businesskey.New()
		for i, pair := range r.Families {
			if !validator.Valid(pair[0], "1", "X") || (i > 0 && pair[0] <= r.Families[i-1][0]) || (pair[1] != pair[0] && pair[1] != RetrievalFamily(pair[0], true)) {
				return false
			}
		}
	default:
		return false
	}
	switch r.Status {
	case "placeholder":
		return r.Abstention.Status == "bootstrap-from-law" && r.Abstention.CalibrationSHA256 == ""
	case "measured":
		return r.Abstention.Status == "measured" && retrievalDigest(r.Abstention.CalibrationSHA256)
	}
	return false
}

func validThreshold(t *float64) bool { return t != nil && *t >= -1 && *t <= 2 }

func retrievalDigest(value string) bool {
	hash, err := hex.DecodeString(value)
	return err == nil && len(hash) == sha256.Size && strings.ToLower(value) == value
}

func RetrievalFamily(code string, cisBenchmark bool) string {
	if cisBenchmark {
		for _, stem := range []string{"debian", "rhel", "ubuntu"} {
			if strings.HasPrefix(code, "cisbench"+stem) {
				return "cis:linux"
			}
		}
		for _, stem := range []string{"kubernetes", "gke", "eks", "aks", "oke", "openshift"} {
			if strings.HasPrefix(code, "cisbench"+stem) {
				return "cis:kubernetes"
			}
		}
	}
	return code
}

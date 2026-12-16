package lexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
)

type Recipe struct {
	Version       int     `json:"version"`
	Algorithm     string  `json:"algorithm"`
	Input         string  `json:"input"`
	Normalization string  `json:"normalization"`
	Tokenizer     string  `json:"tokenizer"`
	HashAlgorithm string  `json:"hash"`
	Dimensions    int     `json:"dimensions"`
	K1            float64 `json:"k1"`
	B             float64 `json:"b"`
	Query         string  `json:"query"`
	Collision     string  `json:"collision"`
}

func Recipe1() Recipe {
	return Recipe{1, "bm25-vn-fold/1", "content-space-prefix", "lower-nfd-mn-dd/1", "unicode-letter-digit/1", "fnv1a32", 1048576, 1.2, 0.75, "hashed-presence", "sum-document"}
}

func Recipe2() Recipe {
	r := Recipe1()
	r.Version = 2
	r.Input = "non-table-neutral-content-space-prefix/1"
	return r
}

func (r Recipe) JSON() ([]byte, error) { return json.Marshal(r) }

func (r Recipe) Hash() string {
	b, err := r.JSON()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func SupportedRecipes() []Recipe { return []Recipe{Recipe1(), Recipe2()} }

func (r Recipe) Supported() bool { return slices.Contains(SupportedRecipes(), r) }

func Decode(raw []byte) (Recipe, error) {
	invalid := errors.New("invalid lexical recipe")
	shape, err := Recipe{}.JSON()
	var want map[string]json.RawMessage
	if err != nil || json.Unmarshal(shape, &want) != nil {
		return Recipe{}, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if open, openErr := decoder.Token(); openErr != nil || open != json.Delim('{') {
		return Recipe{}, invalid
	}
	seen := make(map[string]bool, len(want))
	for decoder.More() {
		token, keyErr := decoder.Token()
		key, isKey := token.(string)
		var value json.RawMessage
		if _, known := want[key]; keyErr != nil || !isKey || !known || seen[key] || decoder.Decode(&value) != nil || string(value) == "null" {
			return Recipe{}, invalid
		}
		seen[key] = true
	}
	var r Recipe
	if len(seen) != len(want) || !exactjson.ValidRecipe(raw) || json.Unmarshal(raw, &r) != nil || !exactjson.MatchesJSON(raw, r) {
		return Recipe{}, invalid
	}
	return r, nil
}

func (r Recipe) validate() error {
	if !r.Supported() {
		return errors.New("unsupported lexical recipe")
	}
	return nil
}

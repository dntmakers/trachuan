package retrieval

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type signingSpellingVector struct {
	Name     string `json:"name"`
	Token    string `json:"token"`
	Kind     string `json:"kind"`
	Signable bool   `json:"signable"`
}

func signableGoToken(token, kind string) bool {
	raw := []byte(token)
	if !json.Valid(raw) || !exactjson.EqualJSON(raw, raw) || strings.ContainsAny(token, "eE") {
		return false
	}
	n, ok := new(big.Rat).SetString(token)
	if !ok || (strings.HasPrefix(token, "-") && n.Sign() == 0) {
		return false
	}
	if n.Sign() != 0 && new(big.Rat).Abs(n).Cmp(big.NewRat(1, 10000)) < 0 {
		return false
	}
	var value any
	switch kind {
	case "integer":
		var n int
		if json.Unmarshal(raw, &n) != nil {
			return false
		}
		value = n
	case "float":
		var n float64
		if json.Unmarshal(raw, &n) != nil {
			return false
		}
		value = n
	case "opaque":
		if strings.ContainsAny(token, ".eE") {
			var n float64
			if json.Unmarshal(raw, &n) != nil {
				return false
			}
			value = n
		} else {
			var n json.Number
			if json.Unmarshal(raw, &n) != nil {
				return false
			}
			value = n
		}
	default:
		return false
	}
	encoded, err := json.Marshal(value)
	return err == nil && bytes.Equal(encoded, raw)
}

func TestSignableGoToken_ManifestBoundary(t *testing.T) {
	for _, tc := range []struct {
		token string
		want  bool
	}{{"0.0001", true}, {"-0.0001", true}, {"0.00009999999999999999", false}, {"0.00001", false}, {"0.000001", false}} {
		for _, kind := range []string{"float", "opaque"} {
			if got := signableGoToken(tc.token, kind); got != tc.want {
				t.Errorf("%s %s: %t, want %t", kind, tc.token, got, tc.want)
			}
		}
	}
}

func TestLawSigningSpellingVectors(t *testing.T) {
	tokens := []string{"0.0", "1", "1.0", "1.50", "0.1", "0.10", "0.10000000000000001", "1e0", "-0", "-0.0", "0.0001", "-0.0001", "0.00009999999999999999", "0.00001", "0.000001", "0.0000001", "1e-7", "100000000000000000000", "1e21", "1000000000000000000000", "9007199254740993", "0.30000000000000004", "1.2", "0.75", "01", "+1", strings.Repeat("9", 401)}
	fixtures := []any{lexical.Recipe1(), lexical.Recipe2(), Recipe2(), Recipe3(), Recipe4(), Recipe5()}
	seen := map[string]bool{}
	for _, value := range tokens {
		seen[value] = true
	}
	var additional []string
	var collect func(any)
	collect = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			for _, child := range v {
				collect(child)
			}
		case []any:
			for _, child := range v {
				collect(child)
			}
		case json.Number:
			token := string(v)
			if strings.ContainsAny(token, ".eE") && !seen[token] {
				seen[token] = true
				additional = append(additional, token)
			}
		}
	}
	for _, fixture := range fixtures {
		raw, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var obj any
		if err = decoder.Decode(&obj); err != nil {
			t.Fatal(err)
		}
		collect(obj)
	}
	for _, name := range []string{"lexical", "retrieval"} {
		path := filepath.Join("..", "..", "deploy", "testdata", "recipes", name+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var cases []struct {
			Recipe string `json:"recipe"`
			Accept bool   `json:"accept"`
		}
		if err = json.Unmarshal(data, &cases); err != nil {
			t.Fatal(err)
		}
		for _, tc := range cases {
			if !tc.Accept {
				continue
			}
			decoder := json.NewDecoder(strings.NewReader(tc.Recipe))
			decoder.UseNumber()
			var obj any
			if err = decoder.Decode(&obj); err != nil {
				t.Fatal(err)
			}
			collect(obj)
		}
	}
	sort.Strings(additional)
	tokens = append(tokens, additional...)
	vectors := []signingSpellingVector{}
	for _, token := range tokens {
		for _, kind := range []string{"integer", "float", "opaque"} {
			vectors = append(vectors, signingSpellingVector{kind + "/" + token, token, kind, signableGoToken(token, kind)})
		}
	}
	want, err := json.MarshalIndent(vectors, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	path := filepath.Join("..", "..", "deploy", "github", "testdata", "law-signing-spelling-vectors.json")
	if os.Getenv("UPDATE_LAW_RECIPE_VECTORS") == "1" {
		if err = os.WriteFile(path, want, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("law signing spelling vectors differ from Go")
	}
}

//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/retrieval"
)

type growthControlKey struct {
	code, version, citation string
}

type growthDocEmbedder struct {
	dims    int
	vectors map[growthControlKey][]float32
}

type growthQueryEmbedder struct {
	dims    int
	vectors map[string][]float32
}

type growthVectorIndex struct {
	Key  string         `json:"key"`
	Hash string         `json:"hash"`
	Rows []build.Vector `json:"rows"`
}

func NewGrowthEmbedders(f GrowthFixture) (build.Embedder, retrieval.Embedder, error) {
	if f.Embedder != "synthetic" {
		return nil, nil, fmt.Errorf("fixture embedder requires synthetic fixture")
	}
	docDims := embedding.DocumentRecipe1().Dimensions
	queryDims := embedding.QueryRecipe1().Dimensions
	if docDims != queryDims || docDims <= 0 {
		return nil, nil, fmt.Errorf("incompatible frozen dense dimensions")
	}
	controls := make(map[growthControlKey][]float32)
	for _, ed := range f.Editions {
		for _, c := range ed.Controls {
			vec, err := expandUnitVector(c.Vector, docDims)
			if err != nil {
				return nil, nil, fmt.Errorf("control vector %s/%s: %w", ed.ID, c.Citation, err)
			}
			controls[growthControlKey{ed.Code, ed.Version, c.Citation}] = vec
		}
	}
	queries := make(map[string][]float32, len(f.CalibrationCases)+len(f.Probes))
	for _, c := range f.CalibrationCases {
		vec, err := expandUnitVector(c.Vector, queryDims)
		if err != nil {
			return nil, nil, fmt.Errorf("calibration vector %s: %w", c.ID, err)
		}
		queries[c.Question] = vec
	}
	for _, p := range f.Probes {
		vec, err := expandUnitVector(p.Vector, queryDims)
		if err != nil {
			return nil, nil, fmt.Errorf("probe vector %s: %w", p.ID, err)
		}
		if prior, exists := queries[p.Question]; exists && !equalFloat32Slice(prior, vec) {
			return nil, nil, fmt.Errorf("conflicting query vector for %q", p.ID)
		}
		queries[p.Question] = vec
	}
	return growthDocEmbedder{dims: docDims, vectors: controls}, growthQueryEmbedder{dims: queryDims, vectors: queries}, nil
}

func expandUnitVector(weights []VectorWeight, dims int) ([]float32, error) {
	if err := validateVectorWeights(weights, true, dims); err != nil {
		return nil, err
	}
	normSq := 0.0
	for _, w := range weights {
		normSq += w.Weight * w.Weight
	}
	norm := math.Sqrt(normSq)
	values := make([]float32, dims)
	checkSq := 0.0
	for _, w := range weights {
		v := float32(w.Weight / norm)
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, fmt.Errorf("non-finite vector component")
		}
		values[w.Dim] = v
		checkSq += float64(v) * float64(v)
	}
	if math.Abs(math.Sqrt(checkSq)-1) > 0.001 {
		return nil, fmt.Errorf("vector norm out of tolerance")
	}
	return values, nil
}

func equalFloat32Slice(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (e growthQueryEmbedder) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}

func (e growthQueryEmbedder) Embed(_ context.Context, text string) (embedding.Vector, error) {
	values, ok := e.vectors[text]
	if !ok {
		return embedding.Vector{}, fmt.Errorf("undeclared growth query")
	}
	copied := make([]float32, len(values))
	copy(copied, values)
	return embedding.Vector{
		Values:     copied,
		TokenCount: 4,
		RecipeHash: embedding.QueryRecipe1().Hash(),
	}, nil
}

func (e growthDocEmbedder) Recipe() string {
	return embedding.StageRecipeHash(embedding.DocumentRecipe1())
}

func (e growthDocEmbedder) Check(context.Context) error { return nil }

func (e growthDocEmbedder) Build(_ context.Context, key string, chunks []build.Chunk, hash string) (build.EmbedResult, error) {
	code, version, err := parseChunkDocumentKey(key)
	if err != nil {
		return build.EmbedResult{}, err
	}
	index := growthVectorIndex{Key: key, Hash: hash, Rows: make([]build.Vector, 0, len(chunks))}
	vectors := make([]byte, 0, len(chunks)*e.dims*4)
	for _, c := range chunks {
		values, ok := e.vectors[growthControlKey{code, version, c.Citation}]
		if !ok {
			return build.EmbedResult{}, fmt.Errorf("undeclared growth chunk %s %s", key, c.Citation)
		}
		text := c.Content + " " + c.ContextPrefix
		input := sha256.Sum256([]byte(text))
		index.Rows = append(index.Rows, build.Vector{
			Ordinal:     c.Ordinal,
			TokenCount:  4,
			InputSHA256: hex.EncodeToString(input[:]),
		})
		for _, v := range values {
			vectors = binary.LittleEndian.AppendUint32(vectors, math.Float32bits(v))
		}
	}
	raw, err := json.Marshal(index)
	if err != nil {
		return build.EmbedResult{}, fmt.Errorf("encode growth vector index: %w", err)
	}
	return build.EmbedResult{Index: raw, Vectors: vectors, Rows: len(chunks)}, nil
}

func (e growthDocEmbedder) Validate(ctx context.Context, artifact build.EmbedArtifact, key string, chunks []build.Chunk, hash string) error {
	_, err := e.Read(ctx, artifact, key, chunks, hash)
	return err
}

func (e growthDocEmbedder) Read(_ context.Context, artifact build.EmbedArtifact, key string, chunks []build.Chunk, hash string) ([]build.Vector, error) {
	var index growthVectorIndex
	if err := json.Unmarshal(artifact.Index, &index); err != nil || index.Key != key || index.Hash != hash || len(index.Rows) != len(chunks) {
		return nil, fmt.Errorf("invalid growth vector index")
	}
	if len(artifact.Vectors) != len(chunks)*e.dims*4 {
		return nil, fmt.Errorf("invalid growth vector length")
	}
	for i := range index.Rows {
		values := make([]float32, e.dims)
		normSq := 0.0
		for j := range values {
			offset := (i*e.dims + j) * 4
			v := math.Float32frombits(binary.LittleEndian.Uint32(artifact.Vectors[offset:]))
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return nil, fmt.Errorf("non-finite growth document vector")
			}
			values[j] = v
			normSq += float64(v) * float64(v)
		}
		if math.Abs(math.Sqrt(normSq)-1) > 0.001 {
			return nil, fmt.Errorf("growth document vector norm out of tolerance")
		}
		index.Rows[i].Values = values
	}
	return index.Rows, nil
}

func parseChunkDocumentKey(key string) (string, string, error) {
	parts := strings.SplitN(key, ":", 3)
	if len(parts) != 3 || (parts[0] != "fw" && parts[0] != "fwp") || parts[1] == "" || parts[2] == "" {
		return "", "", fmt.Errorf("invalid growth document key %q", key)
	}
	return parts[1], parts[2], nil
}

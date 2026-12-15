package serve

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"slices"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type recipe steprecipe.Retrieval

func SupportedRetrievalRecipeVersions() []int { return steprecipe.SupportedRetrievalVersions() }

func (e *Engine) ReleaseRecipeReady() bool {
	return e.recipe.Version == 2 || e.recipe.Version == 4 && e.recipe.Status == "measured"
}

func decodeRecipe(raw []byte, out any) error {
	if target, ok := out.(*recipe); ok {
		decoded, err := steprecipe.DecodeRetrieval(raw)
		if err != nil {
			return ErrUnavailable
		}
		*target = recipe(decoded)
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return ErrUnavailable
	}
	return nil
}

func (r recipe) validate() error {
	if !steprecipe.ValidRetrieval(steprecipe.Retrieval(r)) {
		return ErrUnavailable
	}
	return nil
}

func (e *Engine) validateFamilies() error {
	if e.recipe.Version != 4 {
		return nil
	}
	var expected [][2]string
	for _, v := range e.versions {
		pair := [2]string{v.info.Code, steprecipe.RetrievalFamily(v.info.Code, v.cisBenchmark)}
		if len(expected) == 0 || expected[len(expected)-1] != pair {
			expected = append(expected, pair)
		}
	}
	if !slices.Equal(expected, e.recipe.Families) {
		return ErrUnavailable
	}
	return nil
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

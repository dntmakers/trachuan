package app

import (
	"encoding/json"
	"fmt"
	"io"

	"danny.vn/trachuan/apps/queryembed/internal/bundle"
	"danny.vn/trachuan/internal/embedding"
)

func describe(dir, lib string, out io.Writer, versions func(string) (bundle.Versions, error)) error {
	m, err := bundle.Load(dir)
	if err != nil {
		return fmt.Errorf("load bundle: %w", err)
	}
	v, err := versions(lib)
	if err != nil {
		return fmt.Errorf("initialize library: %w", err)
	}
	recipe, err := bundle.QueryRecipe(m, v)
	if err != nil {
		return fmt.Errorf("build recipe: %w", err)
	}
	return json.NewEncoder(out).Encode(struct {
		Recipe embedding.Recipe `json:"recipe"`
		SHA256 string           `json:"sha256"`
	}{recipe, recipe.Hash()})
}

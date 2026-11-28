package build

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type PDFRuntime interface {
	PDFExtractor
	RuntimeIdentity() string
	VerifyRuntime(context.Context) error
}

func availablePDFRuntime(runtime PDFRuntime) bool {
	if runtime == nil {
		return false
	}
	value := reflect.ValueOf(runtime)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !value.IsNil()
	default:
		return true
	}
}

func parserBinding(id string, entry parse.PDFParser) steprecipe.Binding {
	return steprecipe.Binding{ID: id, Revision: entry.Revision, Layout: entry.Layout, BBox: entry.BBox, SourceSHA: entry.SourceSHA, Replacement: int(entry.Replacement), ReplacementCount: entry.ReplacementCount}
}

func ParserRecipe(id string, table parse.Table, identity string) (map[string]any, string, error) {
	entry, ok := table.Requirements(id)
	if !ok {
		return nil, "", fmt.Errorf("invalid parser configuration")
	}
	if entry.Parse != nil && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(identity) {
		return nil, "", fmt.Errorf("PDF runtime identity required")
	}
	binding := parserBinding(id, entry).Map()
	if entry.Parse == nil {
		identity = ""
	}
	hash, err := parserRecipeHash(binding, identity, stepRecipe("parse"))
	return binding, hash, err
}

func parserRecipeHash(binding map[string]any, identity string, step recipe) (string, error) {
	hashInput := map[string]any{"parser": binding, "pdf_runtime_sha256": identity, "parse_recipe": step}
	data, err := json.Marshal(hashInput)
	if err != nil {
		return "", fmt.Errorf("encode parser recipe: %w", err)
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum), nil
}

func pdfParseRecipe(reg *registry.Registry, identity string, tables ...parse.Table) (recipe, error) {
	var table parse.Table
	if len(tables) > 0 {
		table = tables[0]
	}
	r := stepRecipe("parse")
	needed := false
	selected := map[string]parse.PDFParser{}
	for _, version := range releaseVersions(reg) {
		entry, ok := table.Requirements(version.Parser)
		if !ok || entry.Revision == "" {
			return recipe{}, fmt.Errorf("invalid parser configuration")
		}
		selected[version.Parser] = entry
		needed = needed || table.NeedsPDF(version.Parser)
	}
	ids := make([]string, 0, len(selected))
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parsers := make([]steprecipe.Binding, 0, len(ids))
	for _, id := range ids {
		parsers = append(parsers, parserBinding(id, selected[id]))
	}
	if needed {
		if identity == "" {
			return recipe{}, fmt.Errorf("PDF runtime identity required")
		}
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(identity) {
			return recipe{}, fmt.Errorf("invalid PDF runtime identity")
		}
	} else {
		identity = ""
	}
	r.Parameters = steprecipe.NewParseParameters(parsers, identity).Map()
	return r, nil
}

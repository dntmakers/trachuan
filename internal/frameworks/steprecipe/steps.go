package steprecipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/knowledge"
)

type Step struct {
	Name       string         `json:"name"`
	Version    int            `json:"version"`
	Parameters map[string]any `json:"parameters"`
}

func StepVersions(name string) []int {
	switch name {
	case "snapshot":
		return []int{2, 3, 4}
	case "parse":
		return []int{ParseVersion, 6, 7, 8}
	case "relate":
		return []int{4, 5, 6}
	case "chunk", "embed":
		return []int{1}
	}
	return nil
}

func Relate(version int) Step {
	params := map[string]any{"business_key_forms": businesskey.Forms(), "mapping_scope": "cross-version/2", "gap_counts": "kind-version-subject/1"}
	switch version {
	case 4:
		params["schema"] = "edges/1"
	case 5:
		params["schema"] = "edges/2"
	case 6:
		params["schema"] = "edges/3"
		params["mapping_scope"] = "typed/1"
		params["gap_counts"] = "kind-version-subject-detail/1"
		params["knowledge_rules_version"] = knowledge.RulesVersion
	default:
		return Step{}
	}
	return Step{"relate", version, params}
}

func Chunk() Step {
	return Step{"chunk", 1, map[string]any{"schema": "chunks/1", "limit": 512, "prefix_format_version": 1}}
}

func Embed() Step { return embedFor(embedding.DocumentRecipe1()) }

func embedFor(document embedding.Recipe) Step {
	return Step{"embed", 1, map[string]any{"embedding_recipe_hash": document.Hash(), "law_stage_recipe_hash": embedding.StageRecipeHash(document)}}
}

func DecodeStep(name string, raw []byte, table parse.Table) (Step, error) {
	return decodeStep(name, raw, table, embedding.DocumentRecipe1())
}

func decodeStep(name string, raw []byte, table parse.Table, document embedding.Recipe) (Step, error) {
	var step Step
	invalid := fmt.Errorf("unsupported %s recipe", name)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&step) != nil || step.Name != name || !slices.Contains(StepVersions(name), step.Version) {
		return Step{}, invalid
	}
	var expected Step
	switch name {
	case "snapshot":
		if err := ValidateSnapshotRecipe(raw); err != nil {
			return Step{}, err
		}
		return step, nil
	case "parse":
		if err := ValidateParseRecipeWithTable(raw, table); err != nil {
			return Step{}, err
		}
		return step, nil
	case "relate":
		expected = Relate(step.Version)
	case "chunk":
		var typed struct {
			Parameters struct {
				Limit  int `json:"limit"`
				Prefix int `json:"prefix_format_version"`
			} `json:"parameters"`
		}
		if json.Unmarshal(raw, &typed) != nil {
			return Step{}, invalid
		}
		expected = Chunk()
	case "embed":
		expected = embedFor(document)
	default:
		return Step{}, invalid
	}
	if !exactjson.ValidRecipe(raw) || !exactjson.MatchesJSON(raw, expected) {
		return Step{}, invalid
	}
	return step, nil
}

func DecodeSteps(raw [5]json.RawMessage, table parse.Table, document embedding.Recipe) ([5]Step, error) {
	var steps [5]Step
	for i, name := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		step, err := decodeStep(name, raw[i], table, document)
		if err != nil {
			return [5]Step{}, err
		}
		steps[i] = step
	}
	if !ValidPair(steps[0].Version, steps[1].Version) {
		return [5]Step{}, fmt.Errorf("unsupported snapshot and parse pair")
	}
	return steps, nil
}

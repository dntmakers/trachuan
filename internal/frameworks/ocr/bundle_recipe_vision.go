package ocr

import (
	"bytes"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type visionRecipe struct {
	SchemaVersion    int      `json:"schema_version"`
	ID               string   `json:"id"`
	Renderer         string   `json:"renderer"`
	RendererVersion  string   `json:"renderer_version"`
	MetadataTool     string   `json:"metadata_tool"`
	MetadataArgs     []string `json:"metadata_args"`
	RendererArgs     []string `json:"renderer_args"`
	Endpoint         string   `json:"endpoint"`
	RequestMode      string   `json:"request_mode"`
	Feature          string   `json:"feature"`
	Model            string   `json:"model"`
	LanguageHints    []string `json:"language_hints"`
	RequestVersion   int      `json:"request_version"`
	ResultVersion    int      `json:"result_version"`
	ValidatorVersion int      `json:"validator_version"`
}

func encodeVisionRecipeID(id string) ([]byte, string, error) {
	version, ok := registry.VisionRendererVersion(id)
	if !ok {
		return nil, "", errors.New("unknown Vision recipe")
	}
	recipe := visionRecipe{
		SchemaVersion: 1, ID: id,
		Renderer: "pdftoppm", RendererVersion: version, MetadataTool: "pdfinfo",
		MetadataArgs: []string{"-f", "1", "-l", "500", "-box", "input.pdf"},
		RendererArgs: []string{"-jpeg", "-jpegopt", "quality=90", "-gray", "-f", "{first}", "-l", "{last}", "-r", "{dpi}", "-cropbox", "-scale-to", "{cap}", "input.pdf", "page"},
		Endpoint:     "https://vision.googleapis.com/v1/images:annotate", RequestMode: "direct-inline-jpeg",
		Feature: "DOCUMENT_TEXT_DETECTION", Model: "builtin/latest", LanguageHints: []string{"vi"},
		RequestVersion: 1, ResultVersion: 1, ValidatorVersion: 1,
	}
	data, err := json.Marshal(recipe)
	if err != nil {
		return nil, "", err
	}
	return data, hashLine(data), nil
}

func visionRecipeMatches(id string, ref fileReference) bool {
	data, digest, err := encodeVisionRecipeID(id)
	return err == nil && ref.SHA256 == digest && ref.Size == int64(len(data))
}

func knownVisionRecipe(ref fileReference) bool {
	return visionRecipeMatches(registry.VisionRecipeV1, ref) || visionRecipeMatches(registry.VisionRecipeV2, ref)
}

func decodeVisionRecipe(data []byte) (visionRecipe, error) {
	var recipe visionRecipe
	if json.Unmarshal(data, &recipe) != nil {
		return recipe, errors.New("invalid Vision recipe")
	}
	canonical, _, err := encodeVisionRecipeID(recipe.ID)
	if err != nil || !bytes.Equal(data, canonical) {
		return recipe, errors.New("invalid Vision recipe")
	}
	return recipe, nil
}

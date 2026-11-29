package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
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

func encodeVisionRecipe() ([]byte, string, error) {
	recipe := visionRecipe{
		SchemaVersion: 1, ID: "vision-ocr/builtin-latest/framework-ocr-vision-1",
		Renderer: "pdftoppm", RendererVersion: "26.11.0", MetadataTool: "pdfinfo",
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

func decodeVisionRecipe(data []byte) (visionRecipe, error) {
	var recipe visionRecipe
	canonical, _, err := encodeVisionRecipe()
	if err != nil || !bytes.Equal(data, canonical) || json.Unmarshal(data, &recipe) != nil {
		return recipe, errors.New("invalid Vision recipe")
	}
	return recipe, nil
}

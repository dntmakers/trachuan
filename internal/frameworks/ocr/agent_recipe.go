package ocr

import (
	"encoding/json"
	"errors"
	"unicode/utf8"
)

const agentBrief = `Act as the OCR checker for one batch. Read only the files in {dir} and {dir}/../../instruction.txt, {dir}/../../schema.json and {dir}/../../edition.json. Open each of 1.jpg through {count}.jpg with an image-reading tool so its pixels reach your model, and pair it with the same-numbered .txt file. edition.json names the edition the pages must belong to. Follow instruction.txt exactly and return JSON that matches schema.json, numbering pages 1 through {count}. Write the raw JSON bytes, and nothing else, to {dir}/reply.json. Do not use OCR tools or read any other file. Reply to me with exactly three lines: your runtime model ID, the SHA-256 of reply.json, and its byte length. If you cannot view every image, write nothing and reply with one line: cannot view images.`

type agentRecipe struct {
	SchemaVersion      int    `json:"schema_version"`
	ID                 string `json:"id"`
	RequestMode        string `json:"request_mode"`
	Agent              string `json:"agent"`
	BatchPages         int    `json:"batch_pages"`
	MaxReplyBytes      int    `json:"max_reply_bytes"`
	BriefSHA256        string `json:"brief_sha256"`
	InstructionVersion string `json:"instruction_version"`
	InstructionSHA256  string `json:"instruction_sha256"`
	SchemaVersionID    string `json:"schema_version_id"`
	SchemaSHA256       string `json:"schema_sha256"`
	ResultVersion      int    `json:"result_version"`
	ValidatorVersion   int    `json:"validator_version"`
}

func encodeAgentCheckerRecipe() ([]byte, string, error) {
	if err := validateCurrentRecipe(); err != nil {
		return nil, "", err
	}
	instruction, schema := RecipeDigests()
	recipe := agentRecipe{3, "agent-sol/framework-ocr-check-agent-1", "coding-agent-batches", "sol", 8, 262144, hashLine([]byte(agentBrief)), InstructionVersion, instruction, SchemaVersion, schema, 1, 1}
	data, err := json.Marshal(recipe)
	if err != nil {
		return nil, "", err
	}
	return data, hashLine(data), nil
}

type agentCheckerKey struct {
	VisionManifest    string `json:"vision_manifest,omitempty"`
	CorrectedManifest string `json:"corrected_manifest,omitempty"`
	Recipe            string `json:"recipe"`
	Terms             string `json:"terms"`
	ModelID           string `json:"model_id"`
}

func readingCheckerKey(reading checkerReading, recipe, terms, model string) agentCheckerKey {
	if reading.operation == "corrected_check" {
		return agentCheckerKey{CorrectedManifest: reading.manifest, Recipe: recipe, Terms: terms, ModelID: model}
	}
	return agentCheckerKey{VisionManifest: reading.manifest, Recipe: recipe, Terms: terms, ModelID: model}
}

func (key agentCheckerKey) digest() (string, error) {
	if validHex(key.VisionManifest, 64) == validHex(key.CorrectedManifest, 64) || (key.VisionManifest != "" && key.CorrectedManifest != "") || !validHex(key.Recipe, 64) || !validHex(key.Terms, 64) || key.ModelID == "" || !utf8.ValidString(key.ModelID) {
		return "", errors.New("invalid agent checker key")
	}
	data, err := json.Marshal(key)
	if err != nil {
		return "", err
	}
	return hashLine(data), nil
}

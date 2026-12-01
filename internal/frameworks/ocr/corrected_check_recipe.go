package ocr

import "encoding/json"

const correctedCheckBrief = `Act as the OCR checker for one batch. Read only the input files in {dir}, including binding.json, and {dir}/../../instruction.txt, {dir}/../../schema.json and {dir}/../../edition.json. Open each of 1.jpg through {count}.jpg with an image-reading tool so its pixels reach your model. Pair each image with the same-numbered .txt file. edition.json names the edition the pages must belong to. Follow instruction.txt exactly for the result field. Copy binding.json's object into the binding field. Write the raw JSON matching schema.json, and nothing else, to {dir}/reply.json. Number pages 1 through {count}. Do not use OCR tools or read any other file. Reply to me with exactly three lines: your runtime model ID, the SHA-256 of your reply.json, and its byte length. If you cannot view every image, write nothing and reply with one line: cannot view images.`

const correctedCheckSchema = `{"type":"object","additionalProperties":false,"required":["binding","result"],"properties":{"binding":{"type":"object","additionalProperties":false,"required":["run_id","operation","batch_input_sha256"],"properties":{"run_id":{"type":"string","pattern":"^[0-9a-f]{32}$"},"operation":{"const":"corrected_check"},"batch_input_sha256":{"type":"string","pattern":"^[0-9a-f]{64}$"}}},"result":` + Schema + `}}`

type correctedCheckRecipe struct {
	agentRecipe
	ReplySchemaSHA256 string `json:"reply_schema_sha256"`
}

func encodeCorrectedCheckRecipe() ([]byte, string, error) {
	if err := validateCurrentRecipe(); err != nil {
		return nil, "", err
	}
	instruction, schema := RecipeDigests()
	r := correctedCheckRecipe{agentRecipe{4, "agent-sol/framework-ocr-check-corrected-1", "coding-agent-bound-batches", "sol", 8, 262144, hashLine([]byte(correctedCheckBrief)), InstructionVersion, instruction, SchemaVersion, schema, 1, 1}, hashLine([]byte(correctedCheckSchema))}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, "", err
	}
	return data, hashLine(data), nil
}

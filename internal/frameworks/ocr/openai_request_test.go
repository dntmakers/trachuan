package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAIRecipeBytes(t *testing.T) {
	data, digest, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema_version":2,"id":"gpt-6-astra/high/framework-ocr-check-2","endpoint":"https://api.openai.com/v1/responses","count_endpoint":"https://api.openai.com/v1/responses/input_tokens","api_version":"","request_mode":"direct-inline-page-pairs","model":"gpt-6-astra","effort":"high","thinking":"reasoning-effort","context_tokens":1050000,"max_output_tokens":32000,"request_version":2,"instruction_version":"framework-ocr-instruction-1","instruction_sha256":"e27cb59da6f9111fac050f57777f74164a9519d73962b46b2b24c78766692884","schema_version_id":"framework-ocr-schema-2","schema_sha256":"35c3107647d258dc31062a4fd570902a51c4c78d8b91c04757dd8d29701934e3","result_version":1,"validator_version":1,"image_detail":"high","max_input_tokens":244800,"max_wire_bytes":100000000,"service_tier":"default","price_version":"openai-standard-2026-11-29","count_enabled":false,"image_tokens_max":3001,"image_headroom_percent":1,"input_framing_min_tokens":16384,"input_framing_multiplier":4,"vision_text_bytes_per_token":2}`
	if string(data) != want || digest != hashLine([]byte(want)) {
		t.Fatalf("recipe = %s", data)
	}
	if _, err := decodeCheckerRecipe(data); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAIRequestBytes(t *testing.T) {
	pages := []Page{{Image: []byte("one"), Text: "first"}, {Image: []byte("two"), Text: "second"}}
	data, err := openaiBody(pages)
	if err != nil {
		t.Fatal(err)
	}
	instruction, _ := json.Marshal(Instruction)
	want := `{"model":"gpt-6-astra","input":[{"role":"developer","content":[{"type":"input_text","text":` + string(instruction) + `}]},{"role":"user","content":[{"type":"input_image","image_url":"data:image/jpeg;base64,b25l","detail":"high"},{"type":"input_text","text":"first"},{"type":"input_image","image_url":"data:image/jpeg;base64,dHdv","detail":"high"},{"type":"input_text","text":"second"}]}],"text":{"format":{"type":"json_schema","name":"framework_ocr_check","strict":true,"schema":` + Schema + `}},"reasoning":{"effort":"high"},"max_output_tokens":32000,"store":false,"truncation":"disabled","service_tier":"default","prompt_cache_options":{"mode":"explicit","ttl":"30m"}}`
	if string(data) != want {
		t.Fatalf("request = %s", data)
	}
	empty, err := openaiBody([]Page{{Image: []byte("x"), Text: ""}})
	if err != nil || !strings.Contains(string(empty), `{"type":"input_text","text":""}`) {
		t.Fatal("empty page text is missing")
	}
	if _, err := openaiBody([]Page{{Image: []byte("x"), Text: strings.Repeat("a", maxPageTextBytes+1)}}); err == nil {
		t.Fatal("accepted oversized page")
	}
}

func TestOpenAIRequestUsesRecipe(t *testing.T) {
	recipe := currentOpenAIRecipe()
	recipe.Model = "synthetic-model"
	recipe.Effort = "low"
	recipe.MaxOutputTokens = 42
	recipe.ImageDetail = "synthetic-detail"
	recipe.ServiceTier = "synthetic-tier"
	data, err := openaiBodyWithRecipe([]Page{{Image: []byte("x"), Text: "text"}}, recipe)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"model":"synthetic-model"`, `"effort":"low"`, `"max_output_tokens":42`, `"detail":"synthetic-detail"`, `"service_tier":"synthetic-tier"`} {
		if !strings.Contains(string(data), field) {
			t.Errorf("missing %s in %s", field, data)
		}
	}
}

package ocr

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func settlementResponse(status string, input, output int) string {
	payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[]}`
	text, _ := json.Marshal(payload)
	return fmt.Sprintf(`{"status":%q,"model":"gpt-6-astra","service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%s}]}],"usage":{"input_tokens":%d,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"output_tokens":%d,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, status, text, input, output, input+output)
}

func TestOpenAISettlement_Succeeded(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, settlementResponse("completed", 10, 5), stateSucceeded, "")
}

func TestOpenAISettlement_UsesSentPages(t *testing.T) {
	t.Parallel()
	response := settlementResponse("completed", 10, 5)
	response = strings.Replace(response, `\"findings\":[]`, `\"findings\":[{\"page\":1,\"kind\":\"extra_text\",\"ocr\":\"counterfeit\",\"pdf\":\"\",\"note\":\"x\",\"affects_structure\":\"no\"}]`, 1)
	testOpenAISettlement(t, response, stateFailed, "invalid_result", true)
}

func TestOpenAISettlement_InvalidResult(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, settlementResponse("incomplete", 10, 5), stateFailed, "invalid_result")
}

func TestOpenAISettlement_Overrun(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, settlementResponse("completed", 272001, 32001), stateOverrun, "invalid_result")
}

func TestOpenAISettlement_InputBoundBreach(t *testing.T) {
	t.Parallel()
	for _, input := range []int{100000, 272001} {
		t.Run(fmt.Sprintf("priced %d", input), func(t *testing.T) {
			testOpenAISettlement(t, settlementResponse("completed", input, 5), stateOverrun, "invalid_result")
		})
		t.Run(fmt.Sprintf("unpriced %d", input), func(t *testing.T) {
			response := strings.Replace(settlementResponse("completed", input, 5), `"output_tokens":5`, `"output_tokens":"invalid"`, 1)
			testOpenAISettlement(t, response, stateUnpriced, "unpriced_usage")
		})
	}
}

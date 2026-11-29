package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAIResponse_MismatchedBillingIdentityIsUnpriced(t *testing.T) {
	response := `{"status":"completed","model":"gpt-6-astra","service_tier":"default","output":[],"usage":{"input_tokens":272001,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":272002}}`
	for name, body := range map[string]string{
		"model": strings.Replace(response, `"model":"gpt-6-astra"`, `"model":"other"`, 1),
		"tier":  strings.Replace(response, `"service_tier":"default"`, `"service_tier":"other"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, usage, err := parseOpenAIResponse([]byte(body), []Page{{Image: []byte("x"), Text: "hello"}})
			if err == nil || !usage.Final || !usage.InputValid || usage.Input != 272001 {
				t.Fatalf("usage=%+v err=%v", usage, err)
			}
			if price, priced := openAIPrice(usage); priced || price != 0 {
				t.Fatalf("priced mismatch: %d", price)
			}
		})
	}
}

func TestOpenAIResponse(t *testing.T) {
	payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`
	text, _ := json.Marshal(payload)
	message := `{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":` + string(text) + `}]}`
	usage := `"usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":2,"cache_write_tokens":0},"output_tokens":5,"output_tokens_details":{"reasoning_tokens":3},"total_tokens":15}`
	response := `{"status":"completed","model":"gpt-6-astra","service_tier":"default","output":[{"type":"reasoning"},` + message + `],` + usage + `}`
	pages := []Page{{Image: []byte("x"), Text: "hello"}}
	result, got, err := parseOpenAIResponse([]byte(response), pages)
	if err != nil || result.Verdict != "clean" || got.Input != 10 || got.Cached != 2 || got.Output != 5 || got.Reasoning != 3 || got.Total != 15 {
		t.Fatalf("result=%+v usage=%+v err=%v", result, got, err)
	}
	withWrite := strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3,"cache_write_tokens_details":{"ttl_30m_tokens":3,"ttl_12h_tokens":0}`, 1)
	_, written, err := parseOpenAIResponse([]byte(withWrite), pages)
	if err != nil || written.TTL30mTokens != 3 {
		t.Fatalf("usage=%+v err=%v", written, err)
	}
	inferred := strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3`, 1)
	inferred = strings.Replace(inferred, `"service_tier":"default"`, `"service_tier":"default","prompt_cache_options":{"mode":"explicit","ttl":"30m"}`, 1)
	_, inferredUsage, err := parseOpenAIResponse([]byte(inferred), pages)
	if err != nil || inferredUsage.TTL30mTokens != 3 {
		t.Fatalf("usage=%+v err=%v", inferredUsage, err)
	}
	outside := strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3,"cache_write_tokens_details":{"ttl_30m_tokens":1,"ttl_12h_tokens":2}`, 1)
	_, outsideUsage, err := parseOpenAIResponse([]byte(outside), pages)
	if err == nil || !outsideUsage.Final || outsideUsage.TTL30mTokens != 1 || outsideUsage.TTL12hTokens != 2 {
		t.Fatalf("usage=%+v err=%v", outsideUsage, err)
	}
	unproven := strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3`, 1)
	_, unpriced, err := parseOpenAIResponse([]byte(unproven), pages)
	if err == nil || unpriced.Final || !unpriced.InputValid || unpriced.Input != 10 {
		t.Fatalf("unpriced usage=%+v err=%v", unpriced, err)
	}
	for name, bad := range map[string]string{
		"wrong model":              strings.Replace(response, `"model":"gpt-6-astra"`, `"model":"wrong"`, 1),
		"refusal":                  strings.Replace(response, `"type":"output_text"`, `"type":"refusal"`, 1),
		"extra message":            strings.Replace(response, message, message+`,`+message, 1),
		"extra output":             strings.Replace(response, `{"type":"reasoning"}`, `{"type":"tool_call"}`, 1),
		"incomplete":               strings.Replace(response, `"status":"completed"`, `"status":"incomplete"`, 1),
		"duplicate":                strings.Replace(response, `"model":"gpt-6-astra"`, `"model":"gpt-6-astra","model":"gpt-6-astra"`, 1),
		"bad findings":             strings.Replace(response, `\"readable\":true`, `\"readable\":false`, 1),
		"bad total":                strings.Replace(response, `"total_tokens":15`, `"total_tokens":16`, 1),
		"reasoning exceeds output": strings.Replace(response, `"reasoning_tokens":3`, `"reasoning_tokens":6`, 1),
		"cache overlap":            strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":9,"cache_write_tokens_details":{"ttl_30m_tokens":9,"ttl_12h_tokens":0}`, 1),
		"bad split":                strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3,"cache_write_tokens_details":{"ttl_30m_tokens":2,"ttl_12h_tokens":0}`, 1),
		"unproven writes":          strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3`, 1),
		"12h write":                strings.Replace(response, `"cache_write_tokens":0`, `"cache_write_tokens":3,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":3}`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, u, err := parseOpenAIResponse([]byte(bad), pages)
			if err == nil {
				t.Fatal("accepted invalid response")
			}
			if name == "incomplete" && u.Total != 15 {
				t.Fatalf("lost usage: %+v", u)
			}
		})
	}
}

func TestOpenAIResponsePreservesUsageOnInvalidResult(t *testing.T) {
	pages := []Page{{Image: []byte("x"), Text: "hello"}}
	usage := `"usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":2,"cache_write_tokens":0},"output_tokens":5,"output_tokens_details":{"reasoning_tokens":3},"total_tokens":15}`
	response := `{"status":"completed","model":"gpt-6-astra","service_tier":"default","output":[{"type":"message","type":"message","status":"completed","role":"assistant","content":[]}],` + usage + `}`
	_, got, err := parseOpenAIResponse([]byte(response), pages)
	if err == nil || !got.InputValid || !got.Final || got.Input != 10 || got.Total != 15 {
		t.Fatalf("usage=%+v error=%v", got, err)
	}
	broken := strings.Replace(response, usage, `"usage":{"input_tokens":272001,"output_tokens":5}`, 1)
	_, got, err = parseOpenAIResponse([]byte(broken), pages)
	if err == nil || !got.InputValid || got.Final || got.Input != 272001 {
		t.Fatalf("usage=%+v error=%v", got, err)
	}
	ambiguous := strings.Replace(broken, `"input_tokens":272001`, `"input_tokens":272001,"input_tokens":2`, 1)
	_, got, err = parseOpenAIResponse([]byte(ambiguous), pages)
	if err == nil || got.InputValid {
		t.Fatalf("usage=%+v error=%v", got, err)
	}
}

func TestOpenAIResponseRejectsOutputOverCeiling(t *testing.T) {
	payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`
	text, _ := json.Marshal(payload)
	response := `{"status":"completed","model":"gpt-6-astra","service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":` + string(text) + `}]}],"usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"output_tokens":32001,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":32011}}`
	_, got, err := parseOpenAIResponse([]byte(response), []Page{{Image: []byte("x"), Text: "hello"}})
	if err == nil || !got.Final || got.Output != 32001 {
		t.Fatalf("usage=%+v error=%v", got, err)
	}
}

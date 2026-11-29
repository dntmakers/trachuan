package ocr

import (
	"errors"
	"math"
)

type OpenAIUsage struct {
	Input        int64  `json:"input_tokens"`
	Cached       int64  `json:"cached_tokens"`
	TTL30mTokens int64  `json:"ttl_30m_tokens"`
	TTL12hTokens int64  `json:"ttl_12h_tokens"`
	Output       int64  `json:"output_tokens"`
	Reasoning    int64  `json:"reasoning_tokens"`
	Total        int64  `json:"total_tokens"`
	Model        string `json:"model"`
	ServiceTier  string `json:"service_tier"`
	PriceVersion string `json:"price_version"`
	InputValid   bool   `json:"-"`
	Final        bool   `json:"-"`
}

func openaiString(v *providerValue, name string) (string, error) {
	field, err := v.field(name)
	if err != nil {
		return "", err
	}
	return field.text()
}

func openaiInteger(v *providerValue, name string) (int64, error) {
	field, err := v.field(name)
	if err != nil {
		return 0, err
	}
	value, err := field.integer()
	if err != nil || value < 0 {
		return 0, errors.New("invalid OpenAI usage")
	}
	return value, nil
}

func openaiUsage(tree *providerValue) (OpenAIUsage, error) {
	invalid := func() (OpenAIUsage, error) { return OpenAIUsage{}, errors.New("invalid OpenAI usage") }
	usage, err := tree.field("usage")
	if err != nil || usage == nil || !usage.valid {
		return invalid()
	}
	input, e1 := openaiInteger(usage, "input_tokens")
	output, e2 := openaiInteger(usage, "output_tokens")
	total, e3 := openaiInteger(usage, "total_tokens")
	inDetails, e4 := usage.field("input_tokens_details")
	outDetails, e5 := usage.field("output_tokens_details")
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || inDetails == nil || outDetails == nil {
		return invalid()
	}
	cached, e6 := openaiInteger(inDetails, "cached_tokens")
	writes, e7 := openaiInteger(inDetails, "cache_write_tokens")
	reasoning, e8 := openaiInteger(outDetails, "reasoning_tokens")
	if e6 != nil || e7 != nil || e8 != nil || cached > input || writes > input-cached || reasoning > output || input > math.MaxInt64-output || total != input+output {
		return invalid()
	}
	split, splitErr := inDetails.field("cache_write_tokens_details")
	if splitErr != nil {
		return invalid()
	}
	var ttl30, ttl12 int64
	if split != nil {
		var e9, e10 error
		ttl30, e9 = openaiInteger(split, "ttl_30m_tokens")
		ttl12, e10 = openaiInteger(split, "ttl_12h_tokens")
		if e9 != nil || e10 != nil || ttl30 > writes || ttl12 != writes-ttl30 {
			return invalid()
		}
	} else if writes != 0 {
		options, optionsErr := tree.field("prompt_cache_options")
		if optionsErr != nil || options == nil {
			return invalid()
		}
		mode, e1 := openaiString(options, "mode")
		ttl, e2 := openaiString(options, "ttl")
		if e1 != nil || e2 != nil || mode != "explicit" || ttl != "30m" {
			return invalid()
		}
		ttl30 = writes
	}
	model, err := openaiString(tree, "model")
	if err != nil {
		return invalid()
	}
	tier, err := openaiString(tree, "service_tier")
	if err != nil {
		return invalid()
	}
	return OpenAIUsage{Input: input, Cached: cached, TTL30mTokens: ttl30, TTL12hTokens: ttl12, Output: output, Reasoning: reasoning, Total: total, Model: model, ServiceTier: tier, PriceVersion: currentOpenAIRecipe().PriceVersion, InputValid: true, Final: true}, nil
}

func validOpenAIResultUsage(status string, usage OpenAIUsage, inputBound int64) bool {
	recipe := currentOpenAIRecipe()
	return status == "completed" && usage.Model == recipe.Model && usage.ServiceTier == recipe.ServiceTier && usage.TTL12hTokens == 0 && usage.Output <= int64(recipe.MaxOutputTokens) && (inputBound == 0 || usage.Input <= inputBound)
}

func parseOpenAIResponse(data []byte, pages []Page) (validatedCheck, OpenAIUsage, error) {
	invalid := func(usage OpenAIUsage) (validatedCheck, OpenAIUsage, error) {
		return validatedCheck{}, usage, errors.New("invalid OpenAI response")
	}
	if len(data) > 16*1024*1024 {
		return invalid(OpenAIUsage{})
	}
	tree, err := parseProviderJSON(data, checkerProvider)
	if err != nil || tree == nil {
		return invalid(OpenAIUsage{})
	}
	partial := OpenAIUsage{}
	usageNode, fieldErr := tree.field("usage")
	if fieldErr == nil && usageNode != nil {
		input, inputErr := openaiInteger(usageNode, "input_tokens")
		if inputErr == nil {
			partial.Input, partial.InputValid = input, true
		}
	}
	usage, err := openaiUsage(tree)
	if err != nil {
		return invalid(partial)
	}
	if !tree.valid {
		return invalid(usage)
	}
	status, e1 := openaiString(tree, "status")
	model, e2 := openaiString(tree, "model")
	output, e3 := tree.field("output")
	if e1 != nil || e2 != nil || e3 != nil || !validOpenAIResultUsage(status, usage, 0) || model != usage.Model || output == nil || output.kind != 'a' {
		return invalid(usage)
	}
	var text string
	messages := 0
	for _, item := range output.array {
		kind, kindErr := openaiString(item, "type")
		if kindErr != nil {
			return invalid(usage)
		}
		if kind == "reasoning" {
			continue
		}
		if kind != "message" {
			return invalid(usage)
		}
		messages++
		role, e1 := openaiString(item, "role")
		state, e2 := openaiString(item, "status")
		content, e3 := item.field("content")
		if e1 != nil || e2 != nil || e3 != nil || role != "assistant" || state != "completed" || content == nil || content.kind != 'a' || len(content.array) != 1 {
			return invalid(usage)
		}
		kind, e1 = openaiString(content.array[0], "type")
		text, e2 = openaiString(content.array[0], "text")
		if e1 != nil || e2 != nil || kind != "output_text" {
			return invalid(usage)
		}
	}
	if messages != 1 {
		return invalid(usage)
	}
	result, err := validateCheckPayload([]byte(text), pages)
	if err != nil {
		return invalid(usage)
	}
	return result, usage, nil
}

package ocr

import "errors"

type ClaudeUsage struct {
	Input         int64
	Output        int64
	CacheRead     int64
	CacheCreation int64
	Final         bool
	tree          *providerValue
}

func parseClaudeUsage(data []byte) (ClaudeUsage, error) {
	tree, err := parseProviderJSON(data, checkerProvider)
	if err != nil {
		return ClaudeUsage{}, err
	}
	return usageFromProvider(tree)
}

func usageFromProvider(tree *providerValue) (ClaudeUsage, error) {
	usage, err := tree.field("usage")
	if err != nil || usage == nil || usage.kind != 'o' || !usage.valid {
		return ClaudeUsage{}, errors.New("missing checker usage")
	}
	read := func(name string, required bool) (int64, error) {
		value, err := usage.field(name)
		if err != nil {
			return 0, err
		}
		if value == nil || value.isNull() {
			if required {
				return 0, errors.New("missing checker usage")
			}
			return 0, nil
		}
		return value.integer()
	}
	input, e1 := read("input_tokens", true)
	output, e2 := read("output_tokens", true)
	cacheRead, e3 := read("cache_read_input_tokens", false)
	cacheCreation, e4 := read("cache_creation_input_tokens", false)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || input < 0 || output < 0 || cacheRead < 0 || cacheCreation < 0 {
		return ClaudeUsage{}, errors.New("invalid checker usage")
	}
	return ClaudeUsage{Input: input, Output: output, CacheRead: cacheRead, CacheCreation: cacheCreation, Final: true, tree: tree}, nil
}

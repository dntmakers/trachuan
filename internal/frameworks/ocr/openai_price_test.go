package ocr

import "testing"

func TestOpenAIPrice_RejectsUnknownPriceVersion(t *testing.T) {
	for _, version := range []string{"", "unknown"} {
		recipe := currentOpenAIRecipe()
		usage := OpenAIUsage{Input: 1, Total: 1, Final: true, PriceVersion: version, Model: recipe.Model, ServiceTier: recipe.ServiceTier}
		if price, priced := openAIPrice(usage); priced || price != 0 {
			t.Fatalf("version %q priced at %d", version, price)
		}
	}
}

func TestOpenAIPrice_Usage(t *testing.T) {
	cases := []struct {
		name   string
		usage  OpenAIUsage
		price  int64
		priced bool
	}{
		{"cache buckets", OpenAIUsage{Input: 2000, Cached: 1000, TTL30mTokens: 200, TTL12hTokens: 100, Output: 100, Total: 2100, Final: true}, 18000, true},
		{"round once", OpenAIUsage{Input: 2, TTL30mTokens: 2, Total: 2, Final: true}, 25, true},
		{"round half up", OpenAIUsage{Input: 1, TTL30mTokens: 1, Total: 1, Final: true}, 13, true},
		{"short boundary", OpenAIUsage{Input: 272000, Total: 272000, Final: true}, 2720000, true},
		{"long context", OpenAIUsage{Input: 272001, Cached: 1, TTL30mTokens: 1, TTL12hTokens: 1, Output: 1, Total: 272002, Final: true}, 5440112, true},
		{"nonfinal", OpenAIUsage{Input: 1, Total: 1}, 0, false},
		{"invalid split", OpenAIUsage{Input: 1, Cached: 2, Total: 1, Final: true}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recipe := currentOpenAIRecipe()
			tc.usage.PriceVersion = recipe.PriceVersion
			tc.usage.Model = recipe.Model
			tc.usage.ServiceTier = recipe.ServiceTier
			price, priced := openAIPrice(tc.usage)
			if price != tc.price || priced != tc.priced {
				t.Fatalf("got %d %t", price, priced)
			}
		})
	}
}

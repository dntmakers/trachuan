package ocr

import (
	"math"
	"math/big"
)

func openAIPrice(usage OpenAIUsage) (int64, bool) {
	recipe := currentOpenAIRecipe()
	if usage.Model != recipe.Model || usage.ServiceTier != recipe.ServiceTier || usage.PriceVersion != "openai-standard-2026-11-29" || usage.PriceVersion != recipe.PriceVersion || !usage.Final || usage.Input < 0 || usage.Cached < 0 || usage.TTL30mTokens < 0 || usage.TTL12hTokens < 0 || usage.Output < 0 || usage.Reasoning < 0 || usage.Reasoning > usage.Output || usage.Input > math.MaxInt64-usage.Output || usage.Total != usage.Input+usage.Output || usage.Cached > usage.Input || usage.TTL30mTokens > usage.Input-usage.Cached || usage.TTL12hTokens > usage.Input-usage.Cached-usage.TTL30mTokens {
		return 0, false
	}
	rates := [5]int64{20, 2, 25, 50, 100}
	if usage.Input > 272000 {
		rates = [5]int64{40, 4, 50, 100, 150}
	}
	counts := [5]int64{usage.Input - usage.Cached - usage.TTL30mTokens - usage.TTL12hTokens, usage.Cached, usage.TTL30mTokens, usage.TTL12hTokens, usage.Output}
	sum := new(big.Int)
	for i, count := range counts {
		sum.Add(sum, new(big.Int).Mul(big.NewInt(count), big.NewInt(rates[i])))
	}
	sum.Add(sum, big.NewInt(1))
	sum.Quo(sum, big.NewInt(2))
	if !sum.IsInt64() {
		return 0, false
	}
	return sum.Int64(), true
}

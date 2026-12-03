package build

func aggregateRelateGaps(gaps []Gap) []Gap {
	type key struct{ kind, code, version, citation, detail string }
	counts := map[key]int{}
	for _, gap := range gaps {
		citation := ""
		if gap.Citation != nil {
			citation = *gap.Citation
		}
		counts[key{gap.Kind, gap.Code, gap.Version, citation, gap.Detail}] += gap.Count
	}
	out := make([]Gap, 0, len(counts))
	for k, count := range counts {
		gap := Gap{Kind: k.kind, Code: k.code, Version: k.version, Count: count, Detail: k.detail}
		if k.citation != "" {
			citation := k.citation
			gap.Citation = &citation
		}
		out = append(out, gap)
	}
	return out
}

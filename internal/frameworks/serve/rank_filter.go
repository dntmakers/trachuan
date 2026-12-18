package serve

func (e *Engine) rankFiltered(chunks []candidate, controls, allowed map[int64]*control) rankResult {
	global := e.rank(chunks, controls)
	if len(allowed) == len(controls) {
		return rankResult{hits: global.hits, global: global, globalCount: len(global.hits)}
	}
	result := make([]ranked, 0, len(global.hits))
	seen := map[int64]bool{}
	for _, hit := range global.hits {
		if _, ok := allowed[hit.controlID]; ok {
			result = append(result, hit)
			seen[hit.controlID] = true
		}
	}
	globalCount := len(result)
	restricted := make([]candidate, 0, len(chunks))
	for _, c := range chunks {
		if _, ok := allowed[c.controlID]; ok {
			restricted = append(restricted, c)
		}
	}
	local := e.rank(restricted, allowed)
	for _, hit := range local.hits {
		if !seen[hit.controlID] {
			result = append(result, hit)
		}
	}
	return rankResult{hits: result, global: global, restricted: local, hasRestricted: true, globalCount: globalCount}
}

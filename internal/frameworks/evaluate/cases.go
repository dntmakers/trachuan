package evaluate

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/serve"
)

func freeCaller() serve.Caller {
	return serve.Caller{Readable: func(_ string, access string) bool { return access == "free" }}
}
func fullCaller() serve.Caller {
	return serve.Caller{Readable: func(string, string) bool { return true }}
}
func caseRequest(c GoldenCase, mode string) serve.Request {
	r := serve.Request{Query: c.Question, Limit: 8}
	if mode == "filtered" {
		r.Filters = map[string][]string{"frameworks": {c.Code}}
	}
	return r
}
func controlHandle(c Control) string {
	return "fw:" + c.Code + ":" + c.Version + "#" + businesskey.EncodeCitation(c.Citation)
}
func caseOutcome(c GoldenCase, response serve.Response, err error, controls map[string]Control) CaseOutcome {
	o := CaseOutcome{Miss: !c.Negative, Abstention: "answered", NearHits: []NearHit{}}
	if err != nil {
		o.Error = true
		o.Abstention = "error"
		return o
	}
	if response.Abstain {
		o.Abstention = "abstained"
	}
	target := controls[c.Target]
	for i, h := range response.Hits[:min(8, len(response.Hits))] {
		if h.Handle == c.Target {
			o.Rank = i + 1
			o.Miss = false
		}
		hit, ok := controls[h.Handle]
		if !ok || c.Negative {
			continue
		}
		if hit.Code == c.Code {
			o.FrameworkHits++
			if hit.Version == c.Version {
				o.CurrentHits++
			}
		}
		kind := ""
		switch {
		case hit.Code == c.Code && hit.Version != c.Version:
			kind = "other_version"
		case hit.Code == c.Code && hit.Version == c.Version && target.Parent != nil && *target.Parent == hit.Citation:
			kind = "parent"
		case hit.Code == c.Code && hit.Version == c.Version && hit.Parent != nil && *hit.Parent == target.Citation:
			kind = "child"
		}
		if kind != "" {
			o.NearHits = append(o.NearHits, NearHit{Handle: h.Handle, Kind: kind, Rank: i + 1})
		}
	}
	return o
}

type caseSearch func(serve.Request, serve.Caller) (serve.Response, error)

func scoreCases(ctx context.Context, e EvaluationEngine, request EvaluationRequest) []CaseResult {
	controls := controlIndex(request.Controls)
	results := make([]CaseResult, 0, len(request.Cases))
	for _, c := range request.Cases {
		results = append(results, scoreCase(c, controls, func(r serve.Request, caller serve.Caller) (serve.Response, error) {
			return e.Search(ctx, r, caller)
		}))
	}
	return results
}

func controlIndex(controls []Control) map[string]Control {
	index := map[string]Control{}
	for _, c := range controls {
		index[controlHandle(c)] = c
	}
	return index
}

func scoreCase(c GoldenCase, controls map[string]Control, search caseSearch) CaseResult {
	results := map[string]map[string]CaseOutcome{}
	if modes := caseModes(c); len(modes) > 0 {
		for _, name := range []string{"free-only", "full"} {
			caller := freeCaller()
			if name == "full" {
				caller = fullCaller()
			}
			results[name] = map[string]CaseOutcome{}
			for _, mode := range modes {
				response, err := search(caseRequest(c, mode), caller)
				results[name][mode] = caseOutcome(c, response, err, controls)
			}
		}
	}
	return caseResult(c, results)
}

func caseModes(c GoldenCase) []string {
	switch {
	case c.Adjudication != "accepted" && c.Adjudication != "unverified":
		return nil
	case c.Negative:
		return []string{"open"}
	}
	return []string{"open", "filtered"}
}

func caseResult(c GoldenCase, results map[string]map[string]CaseOutcome) CaseResult {
	r := CaseResult{ID: c.ID, Adjudication: c.Adjudication, Target: c.Target, Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative, Results: results, Filter: map[string]string{}}
	r.CaseSets = map[string]map[string]CaseOutcome{}
	for _, caseSet := range []string{"public", "licensed"} {
		if len(r.Results) > 0 && (caseSet == "licensed" || r.Access == "free" || r.Negative) {
			r.CaseSets[caseSet] = r.Results[caseSetCaller(caseSet)]
		}
		r.Filter[caseSet] = build.CaseFilter(r, caseSet)
	}
	return r
}

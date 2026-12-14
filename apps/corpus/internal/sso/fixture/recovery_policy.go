package fixture

import (
	"context"
	"errors"
	"mime"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

var ErrPolicyBlocked = errors.New("policy check blocked")

type policyEvidence struct {
	line       manifestLine
	completion *ledger.Completion
	retry      int
}

func reconcileBoundCapture(ctx context.Context, binding *CaptureBinding, id string, extra []string, snapshot ledger.FixtureSnapshot, objects ObjectReader) (map[int]Progress, error) {
	progress, err := reconcileCapture(ctx, binding.Manifest, id, extra, snapshot, objects, true, binding.Sync)
	if err != nil {
		if errors.Is(err, ErrPolicyBlocked) {
			return nil, err
		}
		return nil, errors.Join(ErrManifestIncomplete, err)
	}
	return progress, nil
}

func policySuccess(route ledger.Route, outcome string, status int, contentType string, stored, safetyStop bool) bool {
	switch route {
	case ledger.RouteRobots:
		return !safetyStop && stored && outcome == "missing" && status == 404
	case ledger.RouteTerms, ledger.RouteFAQ:
		media, _, err := mime.ParseMediaType(contentType)
		return !safetyStop && stored && err == nil && media == "text/html" && outcome == "recorded" && status == 200
	default:
		return false
	}
}

func isPolicyRoute(route ledger.Route) bool {
	return route == ledger.RouteRobots || route == ledger.RouteTerms || route == ledger.RouteFAQ
}

func validatePolicyProgress(progress map[int]Progress, policies map[int]policyEvidence, rows map[string]*recoveryRow) error {
	for _, number := range []int{1, 3, 4} {
		p := progress[number]
		valid := false
		if p.Done {
			evidence, ok := policies[number]
			expectedRoute := ledger.RouteRobots
			switch number {
			case 3:
				expectedRoute = ledger.RouteTerms
			case 4:
				expectedRoute = ledger.RouteFAQ
			}
			if ok && evidence.line.Route == expectedRoute && evidence.retry+1 == p.Attempts && evidence.completion != nil {
				valid = policySuccess(evidence.line.Route, evidence.line.Outcome, evidence.line.Status, evidence.line.MediaType, evidence.line.SHA256 != "", evidence.completion.Paused || evidence.completion.Overrun)
			}
			if !valid {
				if !ok || evidence.line.Outcome == "redirect" || evidence.line.Outcome == "unexpected_status" || p.Attempts >= 2 {
					return ErrPolicyBlocked
				}
				p.Done = false
				progress[number] = p
			}
		}
		if !valid && p.Attempts >= 2 {
			return ErrPolicyBlocked
		}
		if !valid {
			for _, row := range rows {
				if row.number > number {
					return ErrPolicyBlocked
				}
			}
		}
	}
	return nil
}

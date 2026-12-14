package fixture

import (
	"errors"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func recorderPurpose(route ledger.Route) ledger.Purpose {
	switch route {
	case ledger.RouteRobots, ledger.RouteTerms, ledger.RouteFAQ:
		return ledger.PurposePolicy
	case ledger.RouteHome, ledger.RouteCatalogue:
		return ledger.PurposeDiscovery
	case ledger.RouteAct, ledger.RouteSL, ledger.RouteSupplement, ledger.RouteFragment:
		return ledger.PurposeBody
	default:
		return ""
	}
}
func validateCandidateExtras(extra []string) error {
	if len(extra) > 7 {
		return errors.New("too many extra URLs")
	}
	seen := make(map[string]bool)
	for _, raw := range Candidates() {
		seen[raw] = true
	}
	for _, raw := range extra {
		if _, err := transport.Route(raw); err != nil || seen[raw] {
			return errors.New("invalid or duplicate extra URL")
		}
		seen[raw] = true
	}
	return nil
}

func Candidates() []string {
	const host = "https://sso.agc.gov.sg"
	return []string{
		host + "/robots.txt", host + "/", host + "/Terms-of-Use", host + "/Help/FAQ",
		host + "/Browse/Act/Current/A?PageSize=100", host + "/Browse/Act/Current/S?PageSize=100", host + "/Browse/SL/Current/A?PageSize=100", host + "/Browse/SL/Current/S?PageSize=100", host + "/Browse/SL/Current/S?PageSize=100&PageIndex=2", host + "/Browse/SL/Revoked/S?PageSize=100",
		host + "/Act/PSA2019", host + "/Act/PSA2019/Historical/20200128?DocDate=20190610&ValidDate=20200128", host + "/Act/PSA2019/Historical/20240404?DocDate=20220511&ValidDate=20240404", host + "/Act/PSA2019?ProvIds=Sc1-", host + "/Act/BA1970", host + "/Act/PDPA2012", host + "/Act/CA2018", host + "/SL/PSA2019-RG2?DocDate=20251216", host + "/SL/PSA2019-S810-2019/Historical/20200128?DocDate=20210630&ValidDate=20200128", host + "/SL/PSA2019-RG2?DocDate=20251216&ValidDate=20251217", host + "/SL/PSA2019-S810-2019/Historical/20241004?DocDate=20251216&ValidDate=20241004", host + "/Acts-Supp/2-2019/Published/20190220", host + "/Act/PSA2019?WholeDoc=1",
	}
}

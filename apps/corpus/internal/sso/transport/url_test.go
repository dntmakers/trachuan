package transport

import (
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func TestRoute_ClosedGrammar(t *testing.T) {
	const origin = "https://sso.agc.gov.sg"
	valid := []struct {
		path  string
		route ledger.Route
	}{
		{"/", ledger.RouteHome}, {"/robots.txt", ledger.RouteRobots}, {"/Terms-of-Use", ledger.RouteTerms}, {"/Help/FAQ", ledger.RouteFAQ},
		{"/Browse/Act/Current/A?PageSize=100", ledger.RouteCatalogue}, {"/Browse/Act/Current/S?PageSize=100", ledger.RouteCatalogue}, {"/Browse/SL/Current/A?PageSize=100", ledger.RouteCatalogue}, {"/Browse/SL/Current/S?PageSize=100&PageIndex=2", ledger.RouteCatalogue}, {"/Browse/SL/Revoked/S?PageSize=100", ledger.RouteCatalogue},
		{"/Act/A", ledger.RouteAct}, {"/Act/A?ValidDate=00010101", ledger.RouteAct}, {"/Act/A?ValidDate=99991231", ledger.RouteAct}, {"/Act/PSA2019?WholeDoc=1", ledger.RouteAct}, {"/Act/PSA2019?ProvIds=Sc1-", ledger.RouteFragment},
		{"/SL/A-B?DocDate=20240229", ledger.RouteSL}, {"/SL/A?DocDate=20251216&ValidDate=20251217", ledger.RouteSL},
		{"/Act/A/Historical/20200128?DocDate=20190610&ValidDate=20200128", ledger.RouteAct}, {"/SL/A/Historical/20200128?DocDate=20210630&ValidDate=20200128", ledger.RouteSL}, {"/Acts-Supp/2-2019/Published/20190220", ledger.RouteSupplement},
		{"/Act/" + strings.Repeat("a", 107), ledger.RouteAct},
	}
	for _, tc := range valid {
		t.Run(tc.path, func(t *testing.T) {
			got, err := Route(origin + tc.path)
			if err != nil || got != tc.route {
				t.Fatalf("got %q, %v; want %q", got, err, tc.route)
			}
		})
	}
	invalid := []string{
		"http://sso.agc.gov.sg/", "https://other.example/", "https://sso.agc.gov.sg:443/", "https://user@sso.agc.gov.sg/", origin + "/#", origin + "/Act/%41", origin + "/Act/A%2FB", origin + "/Act/../A", origin + "//", origin + "/Act/A?", origin + "/Act/A?ValidDate=20200101&ValidDate=20200101", origin + "/Act/A?x=1", origin + "/Act/A?ValidDate=20200101&", origin + "/Act/A?ValidDate=", origin + "/Act/A?ValidDate=20200101#x", origin + "/Act/A?ValidDate=20200101 ", origin + "/Act/" + strings.Repeat("a", 108), origin + "/Act/A--B", origin + "/Act/-A", origin + "/Act/A-", origin + "/Act/A?ValidDate=00000101", origin + "/Act/A?ValidDate=20230229", origin + "/Act/A?ValidDate=10000101&WholeDoc=1", origin + "/Act/A?WholeDoc=1", origin + "/Act/PSA2019?WholeDoc=0", origin + "/Act/A?ProvIds=Sc1-", origin + "/Act/PSA2019?ProvIds=Sc2-", origin + "/SL/A", origin + "/SL/A?ValidDate=20200101", origin + "/SL/A?DocDate=20200101&ValidDate=20200101&x=1", origin + "/SL/A?ValidDate=20200101&DocDate=20200101", origin + "/Act/A/Historical/20200101?DocDate=20200101&ValidDate=20200102", origin + "/SL/A/Historical/20200101?ValidDate=20200101", origin + "/Act/A/Historical/20230229?DocDate=20200101&ValidDate=20230229", origin + "/Browse/Act/Current/A", origin + "/Browse/Act/Current/A?PageSize=99", origin + "/Browse/Act/Current/A?PageSize=100&PageIndex=2", origin + "/Browse/SL/Current/S?PageSize=100&PageIndex=3", origin + "/Browse/SL/Current/S?PageIndex=2&PageSize=100", origin + "/Browse/SL/Revoked/A?PageSize=100", origin + "/Browse/Act/Revoked/S?PageSize=100", origin + "/Browse/SL/Current/B?PageSize=100", origin + "/Browse/SL/Current/S?PageSize=100&Sort=Title", origin + "/Acts-Supp/3-2019/Published/20190220", origin + "/SL-Supp/S1-2019/Published/20190220", origin + "/" + strings.Repeat("a", 2048),
	}
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			if _, err := Route(raw); !errors.Is(err, ErrURL) {
				t.Fatalf("accepted %q: %v", raw, err)
			}
		})
	}
}

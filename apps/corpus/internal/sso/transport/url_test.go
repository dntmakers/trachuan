package transport

import (
	"errors"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func TestRoute_URL(t *testing.T) {
	tests := []struct {
		path string
		want ledger.Route
	}{
		{"/robots.txt", ledger.RouteRobots}, {"/", ledger.RouteHome}, {"/Terms-of-Use", ledger.RouteTerms}, {"/Help/FAQ", ledger.RouteFAQ},
		{"/Browse/Act/Current/A?PageSize=100", ledger.RouteCatalogue}, {"/Browse/Act/Current/S?PageSize=100", ledger.RouteCatalogue}, {"/Browse/SL/Current/A?PageSize=100", ledger.RouteCatalogue}, {"/Browse/SL/Current/S?PageSize=100", ledger.RouteCatalogue}, {"/Browse/SL/Current/S?PageSize=100&PageIndex=2", ledger.RouteCatalogue}, {"/Browse/SL/Revoked/S?PageSize=100", ledger.RouteCatalogue},
		{"/Act/PSA2019", ledger.RouteAct}, {"/Act/PSA2019?ValidDate=20200128", ledger.RouteAct}, {"/Act/PSA2019?ValidDate=20240404", ledger.RouteAct}, {"/Act/PSA2019?ProvIds=Sc1-", ledger.RouteFragment}, {"/Act/BA1970", ledger.RouteAct}, {"/Act/PDPA2012", ledger.RouteAct}, {"/Act/CA2018", ledger.RouteAct},
		{"/SL/PSA2019-S810-2019", ledger.RouteSL}, {"/SL/PSA2019-S810-2019/Historical/20200128", ledger.RouteSL}, {"/SL/PDPA2012-S63-2021", ledger.RouteSL}, {"/SL/PDPA2012-S64-2021", ledger.RouteSL}, {"/Acts-Supp/2-2019/Published/20190220", ledger.RouteSupplement}, {"/Act/PSA2019?WholeDoc=1", ledger.RouteAct},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, err := Route("https://sso.agc.gov.sg" + tt.path)
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	for _, raw := range []string{"http://sso.agc.gov.sg/", "https://sso.agc.gov.sg:443/", "https://sso.agc.gov.sg./", "https://user@sso.agc.gov.sg/", "https://sso.agc.gov.sg/#x", "https://sso.agc.gov.sg/Act/%41", "https://sso.agc.gov.sg/Act/../x", "https://sso.agc.gov.sg/Act/A?ValidDate=20230229", "https://sso.agc.gov.sg/Browse/Act/Current/A?PageSize=01", "https://sso.agc.gov.sg/Act/A?WholeDoc=1&WholeDoc=1", "https://sso.agc.gov.sg/Act/A?x=1", "https://sso.agc.gov.sg/Act/A?", "https://sso.agc.gov.sg/Act/A?WholeDoc=1&"} {
		t.Run(raw, func(t *testing.T) {
			if _, err := Route(raw); !errors.Is(err, ErrURL) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

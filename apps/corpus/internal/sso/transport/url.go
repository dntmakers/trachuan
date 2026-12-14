package transport

import (
	"errors"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

const Host = "sso.agc.gov.sg"

var ErrURL = errors.New("invalid SSO URL")

func Route(raw string) (ledger.Route, error) {
	invalid := func() (ledger.Route, error) { return "", ErrURL }
	const origin = "https://" + Host
	if len(raw) > 2048 || !strings.HasPrefix(raw, origin+"/") {
		return invalid()
	}
	path, query, hasQuery := strings.Cut(raw[len(origin):], "?")
	switch path {
	case "/":
		if !hasQuery {
			return ledger.RouteHome, nil
		}
	case "/robots.txt":
		if !hasQuery {
			return ledger.RouteRobots, nil
		}
	case "/Terms-of-Use":
		if !hasQuery {
			return ledger.RouteTerms, nil
		}
	case "/Help/FAQ":
		if !hasQuery {
			return ledger.RouteFAQ, nil
		}
	case "/Acts-Supp/2-2019/Published/20190220":
		if !hasQuery {
			return ledger.RouteSupplement, nil
		}
	case "/Browse/Act/Current/A", "/Browse/Act/Current/S", "/Browse/SL/Current/A", "/Browse/SL/Current/S", "/Browse/SL/Revoked/S":
		if hasQuery && (query == "PageSize=100" || (path == "/Browse/SL/Current/S" && query == "PageSize=100&PageIndex=2")) {
			return ledger.RouteCatalogue, nil
		}
	}
	parts := strings.Split(path, "/")
	if (len(parts) != 3 && len(parts) != 5) || parts[0] != "" || (parts[1] != "Act" && parts[1] != "SL") || !validCode(parts[2]) {
		return invalid()
	}
	route := ledger.RouteAct
	if parts[1] == "SL" {
		route = ledger.RouteSL
	}
	if len(parts) == 5 {
		if parts[3] != "Historical" || !validRouteDate(parts[4]) || !hasQuery {
			return invalid()
		}
		doc, valid, ok := strings.Cut(query, "&ValidDate=")
		if !ok || !strings.HasPrefix(doc, "DocDate=") || !validRouteDate(strings.TrimPrefix(doc, "DocDate=")) || valid != parts[4] {
			return invalid()
		}
		return route, nil
	}
	if parts[1] == "Act" {
		if !hasQuery {
			return route, nil
		}
		if strings.HasPrefix(query, "ValidDate=") && validRouteDate(strings.TrimPrefix(query, "ValidDate=")) {
			return route, nil
		}
		if parts[2] == "PSA2019" && query == "WholeDoc=1" {
			return route, nil
		}
		if parts[2] == "PSA2019" && query == "ProvIds=Sc1-" {
			return ledger.RouteFragment, nil
		}
		return invalid()
	}
	if !hasQuery || !strings.HasPrefix(query, "DocDate=") {
		return invalid()
	}
	doc, valid, hasValid := strings.Cut(strings.TrimPrefix(query, "DocDate="), "&ValidDate=")
	if !validRouteDate(doc) || (hasValid && !validRouteDate(valid)) {
		return invalid()
	}
	return route, nil
}

func validCode(code string) bool {
	if len(code) == 0 || len(code) > 107 {
		return false
	}
	previousHyphen := true
	for i := range len(code) {
		c := code[i]
		if c == '-' {
			if previousHyphen {
				return false
			}
			previousHyphen = true
			continue
		}
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
		previousHyphen = false
	}
	return !previousHyphen
}

func validRouteDate(s string) bool {
	if len(s) != 8 || s[:4] == "0000" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	_, err := time.Parse("20060102", s)
	return err == nil
}

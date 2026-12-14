package transport

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

const Host = "sso.agc.gov.sg"

var ErrURL = errors.New("invalid SSO URL")

func Route(raw string) (ledger.Route, error) {
	invalid := func() (ledger.Route, error) { return "", ErrURL }
	if len(raw) > 2048 || len(raw) == 0 {
		return invalid()
	}
	for i := range len(raw) {
		if raw[i] <= ' ' || raw[i] > '~' || strings.ContainsRune("\\%", rune(raw[i])) {
			return invalid()
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != Host || u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") || u.ForceQuery {
		return invalid()
	}
	if u.Path == "/" && u.RawQuery == "" {
		return ledger.RouteHome, nil
	}
	segments := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	for _, part := range segments {
		if part == "" || part == "." || part == ".." {
			return invalid()
		}
	}
	simple := map[string]ledger.Route{"/robots.txt": ledger.RouteRobots, "/Terms-of-Use": ledger.RouteTerms, "/Help/FAQ": ledger.RouteFAQ}
	if route, ok := simple[u.Path]; ok && u.RawQuery == "" {
		return route, nil
	}
	if u.RawQuery != "" {
		for _, part := range strings.Split(u.RawQuery, "&") {
			if part == "" {
				return invalid()
			}
		}
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return invalid()
	}
	for _, v := range q {
		if len(v) != 1 || v[0] == "" {
			return invalid()
		}
	}
	match := func(pattern, s string) bool { ok, _ := regexp.MatchString(pattern, s); return ok }
	validDate := func(s string) bool {
		if !match(`^[0-9]{8}$`, s) {
			return false
		}
		_, e := time.Parse("20060102", s)
		return e == nil
	}
	if len(segments) == 4 && segments[0] == "Browse" && (segments[1] == "Act" || segments[1] == "SL") && match(`^[A-Za-z]{1,16}$`, segments[2]) && match(`^[A-Za-z0-9]{1,16}$`, segments[3]) {
		for k, v := range q {
			if k != "PageSize" && k != "PageIndex" {
				return invalid()
			}
			if !match(`^(0|[1-9][0-9]*)$`, v[0]) {
				return invalid()
			}
			n, e := strconv.Atoi(v[0])
			if e != nil || (k == "PageSize" && (n < 1 || n > 500)) || (k == "PageIndex" && n > 100000) {
				return invalid()
			}
		}
		return ledger.RouteCatalogue, nil
	}
	if (len(segments) == 2 || len(segments) == 4) && (segments[0] == "Act" || segments[0] == "SL") && len(segments[1]) <= 107 && match(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`, segments[1]) {
		if len(segments) == 4 && (segments[0] != "SL" || segments[2] != "Historical" || !validDate(segments[3])) {
			return invalid()
		}
		for k, v := range q {
			switch k {
			case "ValidDate":
				if !validDate(v[0]) {
					return invalid()
				}
			case "ProvIds":
				if !match(`^[A-Za-z0-9-]{1,64}$`, v[0]) {
					return invalid()
				}
			case "WholeDoc":
				if v[0] != "1" {
					return invalid()
				}
			default:
				return invalid()
			}
		}
		if _, ok := q["ProvIds"]; ok {
			return ledger.RouteFragment, nil
		}
		if segments[0] == "Act" {
			return ledger.RouteAct, nil
		}
		return ledger.RouteSL, nil
	}
	if len(segments) == 4 && len(q) == 0 && segments[2] == "Published" && validDate(segments[3]) && ((segments[0] == "Acts-Supp" && match(`^[0-9]+-[0-9]{4}$`, segments[1])) || (segments[0] == "SL-Supp" && match(`^S[0-9]+-[0-9]{4}$`, segments[1]))) {
		return ledger.RouteSupplement, nil
	}
	return invalid()
}

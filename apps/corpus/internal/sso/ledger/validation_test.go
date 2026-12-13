package ledger

import (
	"strings"
	"testing"
	"time"
)

func TestReservation_ValidatesBoundsAndEnums(t *testing.T) {
	base := Reservation{ID: "id", Scope: "fixture:test", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), MaxBytes: 10, MaxAttempts: 2, TotalBytes: 20}
	for _, tc := range []struct {
		name   string
		change func(*Reservation)
		valid  bool
	}{
		{"valid", func(*Reservation) {}, true},
		{"route", func(r *Reservation) { r.Route = "unknown" }, false},
		{"purpose", func(r *Reservation) { r.Purpose = "unknown" }, false},
		{"negative retry", func(r *Reservation) { r.RetryOrdinal = -1 }, false},
		{"retry one", func(r *Reservation) { r.RetryOrdinal = 1 }, true},
		{"retry two", func(r *Reservation) { r.RetryOrdinal = 2 }, false},
		{"over total", func(r *Reservation) { r.MaxBytes = 21 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.change(&r)
			err := validateReservation(r)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}

func TestEnums_AcceptsDefinedValues(t *testing.T) {
	for _, route := range []Route{RouteRobots, RouteTerms, RouteFAQ, RouteHome, RouteCatalogue, RouteHistory, RouteAct, RouteSL, RouteSupplement, RouteFragment} {
		if !validRoute(route) {
			t.Errorf("route %q rejected", route)
		}
	}
	for _, purpose := range []Purpose{PurposePolicy, PurposeDiscovery, PurposeExpansion, PurposeBody, PurposeConditional, PurposeControl, PurposeFallback} {
		if !validPurpose(purpose) {
			t.Errorf("purpose %q rejected", purpose)
		}
	}
	for _, outcome := range []Outcome{OutcomeSuccess, OutcomeFailure, OutcomeRefused, OutcomeInterrupted, OutcomeDenied} {
		if !validOutcome(outcome) {
			t.Errorf("outcome %q rejected", outcome)
		}
	}
}

func TestIdentifiers_Validate(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{"a", true}, {"a-1-b", true}, {strings.Repeat("a", 64), true}, {"", false}, {strings.Repeat("a", 65), false}, {"-a", false}, {"a-", false}, {"a--b", false}, {"A", false}, {"a/b", false}, {"é", false},
	} {
		if got := validID(tc.value); got != tc.valid {
			t.Errorf("validID(%q)=%v", tc.value, got)
		}
	}
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{strings.Repeat("a0", 32), true}, {strings.Repeat("f", 64), true}, {strings.Repeat("g", 64), false}, {strings.Repeat("A", 64), false}, {strings.Repeat("a", 63), false},
	} {
		if got := validItem(tc.value); got != tc.valid {
			t.Errorf("validItem(%q)=%v", tc.value, got)
		}
	}
}

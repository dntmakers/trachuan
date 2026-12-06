package adminportal

import (
	"net/url"
	"strings"
	"testing"
)

func TestPositiveIDRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"0", "-1", "+1", " 1", "9223372036854775808", "1x"} {
		if _, err := positiveID(value); err == nil {
			t.Errorf("positiveID(%q) accepted", value)
		}
	}
	if got, err := positiveID("42"); err != nil || got != 42 {
		t.Fatalf("positiveID(42) = %d, %v", got, err)
	}
}

func TestRecipientLockResetsInvalidAndDifferentAddresses(t *testing.T) {
	for _, input := range []string{"broken", "other@example.com", ""} {
		got, err := recipient(input, "owner@example.com", false)
		if err == nil || got != "owner@example.com" {
			t.Errorf("recipient(%q) = %q, %v", input, got, err)
		}
	}
	got, err := recipient("owner@EXAMPLE.COM", "owner@example.com", false)
	if err != nil || got != "owner@example.com" {
		t.Fatalf("recipient = %q, %v", got, err)
	}
}

func TestHistoryFiltersRejectInvalidValues(t *testing.T) {
	for _, query := range []string{"action=delete", "reason=other", "scope=Bad", "entry=%23%2301", "before=-1", "entry=0", "scope=" + strings.Repeat("a", 65)} {
		values, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := historyFilter(values); err == nil {
			t.Errorf("accepted %q", query)
		}
	}
	scope := strings.Repeat("a", 64)
	if got, err := historyFilter(url.Values{"scope": {scope}}); err != nil || got.Scope != scope {
		t.Fatalf("64-byte scope = %+v, %v", got, err)
	}
	values := url.Values{"action": {"revoke"}, "reason": {"restore"}, "scope": {"*"}, "entry": {"#42"}, "before": {"15"}}
	got, err := historyFilter(values)
	if err != nil || got.Entry != 42 || got.Before != 15 || got.Action != "revoke" || got.Reason != "restore" || got.Scope != "*" {
		t.Fatalf("filter = %+v, %v", got, err)
	}
}

func TestFieldsRejectUnknownAndRepeated(t *testing.T) {
	for _, values := range []url.Values{{"id": {"1", "2"}}, {"extra": {"x"}}} {
		if validFields(values, "id") {
			t.Errorf("accepted %v", values)
		}
	}
	if !validFields(url.Values{"id": {"1"}}, "id") {
		t.Fatal("rejected valid field")
	}
}

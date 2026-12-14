package fixture

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestRecorderPurpose_Mapping(t *testing.T) {
	for i, raw := range Candidates() {
		route, err := transport.Route(raw)
		if err != nil {
			t.Fatal(err)
		}
		want := ledger.PurposeBody
		if i == 0 || i == 2 || i == 3 {
			want = ledger.PurposePolicy
		}
		if i == 1 || (i >= 4 && i <= 9) {
			want = ledger.PurposeDiscovery
		}
		for retry := 0; retry < 2; retry++ {
			if got := recorderPurpose(route); got != want {
				t.Errorf("candidate %d retry %d got %s want %s", i+1, retry, got, want)
			}
		}
	}
	for _, raw := range []string{"https://sso.agc.gov.sg/Act/NEW", "https://sso.agc.gov.sg/SL/NEW?DocDate=20200101"} {
		route, err := transport.Route(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := recorderPurpose(route); got != ledger.PurposeBody {
			t.Errorf("extra %s got %s", raw, got)
		}
	}
	if recorderPurpose(ledger.Route("history")) != "" {
		t.Error("history admitted")
	}
}

func TestCandidates_ExtraValidation(t *testing.T) {
	for _, tc := range []struct {
		extra []string
		valid bool
	}{
		{[]string{"https://sso.agc.gov.sg/Act/NEW"}, true},
		{[]string{"https://sso.agc.gov.sg/Act/NEW", "https://sso.agc.gov.sg/Act/NEW"}, false},
		{[]string{Candidates()[0]}, false},
		{[]string{"https://sso.agc.gov.sg/Act/NEW?token=secret"}, false},
		{[]string{"http://sso.agc.gov.sg/Act/NEW"}, false},
	} {
		if err := validateCandidateExtras(tc.extra); (err == nil) != tc.valid {
			t.Errorf("extras %v error %v", tc.extra, err)
		}
	}
}

func TestCandidates_Design(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller unavailable")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../../docs/design/sg-sources.md"))
	if err != nil {
		t.Fatal(err)
	}
	r := regexp.MustCompile("(?m)^\\|\\s+[0-9]+\\s+\\| `([^`]+)`\\s+\\|")
	matches := r.FindAllStringSubmatch(string(data), -1)
	var want []string
	for _, m := range matches {
		want = append(want, m[1])
	}
	seen := make(map[string]bool)
	for _, candidate := range Candidates() {
		if seen[candidate] {
			t.Errorf("duplicate candidate %q", candidate)
		}
		seen[candidate] = true
		if _, err := transport.Route(candidate); err != nil {
			t.Errorf("candidate %q rejected: %v", candidate, err)
		}
	}
	if len(want) != 23 || !reflect.DeepEqual(Candidates(), want) {
		t.Fatalf("got %v, want %v", Candidates(), want)
	}
}

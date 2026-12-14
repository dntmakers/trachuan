package fixture

import (
	"context"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestPermission_SingaporeDate(t *testing.T) {
	for _, tt := range []struct {
		date  string
		valid bool
	}{{"2026-12-14", true}, {"2026-12-13", true}, {"2026-12-11", false}, {"2026-12-15", false}} {
		t.Run(tt.date, func(t *testing.T) {
			cfg, _, _, _, _, _ := configForTest()
			base := cfg.Permission
			cfg.Permission = func() (Permission, error) { p, e := base(); p.Reviewed = tt.date; return p, e }
			cfg.Now = func() time.Time { return time.Date(2026, 12, 13, 19, 30, 0, 0, time.UTC) }
			if got := checkPermission(cfg) == nil; got != tt.valid {
				t.Fatalf("valid %v want %v", got, tt.valid)
			}
		})
	}
}

type advancingFetcher struct {
	*fakeFetcher
	after func()
}

func (f advancingFetcher) Fetch(ctx context.Context, request transport.Request) (transport.Response, error) {
	response, err := f.fakeFetcher.Fetch(ctx, request)
	f.after()
	return response, err
}

func TestCapture_PermissionBecomesStale(t *testing.T) {
	cfg, fetch, _, _, _, _ := configForTest()
	now := time.Date(2026, 12, 13, 19, 29, 0, 0, time.UTC)
	cfg.Now = func() time.Time { return now }
	cfg.Fetcher = advancingFetcher{fakeFetcher: fetch, after: func() { now = time.Date(2026, 12, 14, 19, 30, 0, 0, time.UTC) }}
	base := cfg.Permission
	cfg.Permission = func() (Permission, error) { p, e := base(); p.Reviewed = "2026-12-12"; return p, e }
	fetch.responses = []transport.Response{{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("not found")}}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Stopped != "permission" || fetch.calls != 1 {
		t.Fatalf("result %+v err %v calls %d", result, err, fetch.calls)
	}
}

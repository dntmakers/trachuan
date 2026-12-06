package adminportal

import (
	"net/http/httptest"
	"testing"
)

type observedMetric struct {
	name   string
	labels map[string]string
	value  float64
}
type metricCollector struct{ entries []observedMetric }

func (m *metricCollector) Observe(name string, labels map[string]string, value float64) {
	m.entries = append(m.entries, observedMetric{name, labels, value})
}

func TestMetrics_ClosedLabels(t *testing.T) {
	metrics := &metricCollector{}
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Metrics: metrics})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://admin.example.com/private-value?secret=value", nil)
	p.ServeHTTP(httptest.NewRecorder(), r)
	if len(metrics.entries) != 3 {
		t.Fatalf("got %d observations", len(metrics.entries))
	}
	for _, e := range metrics.entries {
		switch e.name {
		case "trachuan_admin_verifier_total":
			if len(e.labels) != 1 || e.labels["outcome"] != "missing" {
				t.Fatalf("%v", e.labels)
			}
		case "trachuan_admin_requests_total", "trachuan_admin_request_duration_seconds":
			if len(e.labels) != 2 || e.labels["route"] != "other" || e.labels["outcome"] != "not_found" {
				t.Fatalf("%v", e.labels)
			}
		default:
			t.Fatalf("unexpected metric %s", e.name)
		}
	}
}

func TestRouteLabel_ClosedTable(t *testing.T) {
	cases := []struct{ method, path, label, outcome string }{
		{"GET", "/", "root", ""},
		{"GET", "/allowlist", "allowlist", ""},
		{"POST", "/allowlist/allow", "allow", ""},
		{"GET", "/allowlist/revoke", "revoke_confirm", ""},
		{"POST", "/allowlist/revoke", "revoke", ""},
		{"GET", "/allowlist/history", "history", ""},
		{"GET", "/static/admin.css", "stylesheet", ""},
		{"POST", "/", "other", "method"},
		{"GET", "/missing", "other", "not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			label, outcome := routeLabel(tc.method, tc.path)
			if label != tc.label || outcome != tc.outcome {
				t.Fatalf("got %q, %q; want %q, %q", label, outcome, tc.label, tc.outcome)
			}
		})
	}
}

package ocr

import (
	"net/http"
	"testing"
)

func TestProfile_Identity(t *testing.T) {
	p := Profile{ClientEmail: "service@example.test", ProjectID: "project", OrganizationID: "org", WorkspaceID: "workspace"}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"google matches", p.MatchGoogle([]byte(`{"type":"service_account","client_email":"service@example.test","project_id":"project"}`)), true},
		{"google wrong", p.MatchGoogle([]byte(`{"type":"service_account","client_email":"other@example.test","project_id":"project"}`)), false},
		{"google missing", p.MatchGoogle([]byte(`{"client_email":"service@example.test"}`)), false},
		{"claude matches", p.MatchClaude(http.Header{"Anthropic-Organization-Id": {"org"}, "Anthropic-Workspace-Id": {"workspace"}}), true},
		{"claude missing", p.MatchClaude(http.Header{"Anthropic-Organization-Id": {"org"}}), false},
		{"claude duplicate", p.MatchClaude(http.Header{"Anthropic-Organization-Id": {"org", "other"}, "Anthropic-Workspace-Id": {"workspace"}}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (tc.err == nil) != tc.want {
				t.Fatalf("error = %v", tc.err)
			}
		})
	}
}

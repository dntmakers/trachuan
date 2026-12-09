package releaseverify

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPolicy_ConnectorUpstream(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal(embeddedPolicy, &m); err != nil {
		t.Fatal(err)
	}
	m["upstream"] = map[string]any{"caddy": "docker.io/library/caddy", "cloudflared": "docker.io/cloudflare/cloudflared"}
	m["secrets"] = []any{"google_client_secret", "smtp_username", "smtp_password", "account_keys", "server_frameworks_key", "postgres_password", "auth_db_password", "corpus_reader_password", "activator_db_password", "backup_s3_key", "backup_s3_key_secret", "auth_admin_portal_db_password", "server_admin_owner_email", "cloudflared_tunnel_token"}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parsePolicy(data); err != nil {
		t.Fatal(err)
	}
}

func TestPolicy_ActivationRecordVersion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		want  int
	}{
		{"default", "", 1},
		{"explicit one", `, "activation_record_version": 1`, 1},
		{"explicit two", `, "activation_record_version": 2`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(strings.Replace(string(embeddedPolicy), `"version": 1`, `"version": 1`+tc.field, 1))
			got, err := parsePolicy(data)
			if err != nil {
				t.Fatal(err)
			}
			if got.activationRecordVersion != tc.want {
				t.Fatalf("got %d, want %d", got.activationRecordVersion, tc.want)
			}
		})
	}
}

func TestPolicy_RejectsAmbiguousEncoding(t *testing.T) {
	badUTF8 := []byte(strings.Replace(string(embeddedPolicy), `"workflow_path": "`, `"workflow_path": "`+string([]byte{0xff}), 1))
	if _, err := parsePolicy(badUTF8); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
	for _, replacement := range []string{`"version":1.0`, `"version":1,"version":1`} {
		data := []byte(strings.Replace(string(embeddedPolicy), `"version": 1`, replacement, 1))
		if _, err := parsePolicy(data); err == nil {
			t.Fatalf("accepted %s", replacement)
		}
	}
}

func TestPolicy_RejectsMalformed(t *testing.T) {
	var original map[string]any
	if err := json.Unmarshal(embeddedPolicy, &original); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(map[string]any)
	}{
		{"unknown field", func(m map[string]any) { m["extra"] = 1 }},
		{"missing field", func(m map[string]any) { delete(m, "issuer") }},
		{"non-string issuer", func(m map[string]any) { m["issuer"] = true }},
		{"empty issuer", func(m map[string]any) { m["issuer"] = "" }},
		{"non-string workflow path", func(m map[string]any) { m["workflow_path"] = true }},
		{"wrong version", func(m map[string]any) { m["version"] = 2 }},
		{"boolean version", func(m map[string]any) { m["version"] = true }},
		{"unanchored identity", func(m map[string]any) { m["corpus_identity"] = map[string]any{"dntmakers/trachuan": "bad"} }},
		{"python-only identity", func(m map[string]any) { m["corpus_identity"] = map[string]any{"dntmakers/trachuan": "^(?=x)x$"} }},
		{"invalid repositories", func(m map[string]any) { m["repositories"] = []any{} }},
		{"bad floor", func(m map[string]any) { m["release_floor"] = 0 }},
		{"bad extension", func(m map[string]any) { m["extensions"] = []any{"vector", "bad"} }},
		{"unknown secret", func(m map[string]any) { m["secrets"] = []any{"bad"} }},
		{"bad image", func(m map[string]any) { m["images"] = map[string]any{} }},
		{"bad frameworks", func(m map[string]any) { m["frameworks"] = map[string]any{} }},
		{"wrong trust root", func(m map[string]any) { m["sigstore_trust_root"] = "other" }},
	}
	if _, err := parsePolicy(embeddedPolicy); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(embeddedPolicy, &m); err != nil {
				t.Fatal(err)
			}
			tc.change(m)
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parsePolicy(b); err == nil {
				t.Fatal("accepted invalid policy")
			}
		})
	}
}

func TestPolicy_EmbeddedListsRuntimePassword(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal(embeddedPolicy, &m); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, name := range m["secrets"].([]any) {
		found = found || name == "auth_runtime_db_password"
	}
	if !found {
		t.Fatal("embedded policy omits auth_runtime_db_password")
	}
}

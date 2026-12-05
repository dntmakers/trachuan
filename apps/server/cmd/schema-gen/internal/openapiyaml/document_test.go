package openapiyaml

import (
	"strings"
	"testing"

	"danny.vn/trachuan/apps/server/internal/mcpapi"
)

func TestParse_RejectsInvalidDocuments(t *testing.T) {
	cases := []struct {
		name, data, want string
	}{
		{"empty", "", "parse openapi document"},
		{"syntax", "openapi: [\n", "parse openapi document"},
		{"two documents", fixture + "---\nopenapi: 3.1.0\n", "more than one YAML document"},
		{"sequence root", "- openapi\n", "root must be a mapping"},
		{"no components", "openapi: 3.1.0\n", "components.schemas mapping"},
		{"schemas sequence", "components:\n  schemas: []\n", "components.schemas mapping"},
		{"schemas alias", "x: &s {}\ncomponents:\n  schemas: *s\n", "components.schemas mapping"},
		{"missing owned", strings.Replace(fixture, "    ChangeDocumentKey: {}\n", "", 1), "missing ChangeDocumentKey"},
		{"duplicate owned", fixture + "    ChangeDocumentKey: {}\n", `duplicate key "ChangeDocumentKey"`},
		{"duplicate quoted owned", fixture + "    'ChangesResult': {}\n", `duplicate key "ChangesResult"`},
		{"duplicate unrelated", strings.Replace(fixture, "info: {title: fixture,", "info: {title: fixture, title: other,", 1), `duplicate key "title"`},
		{"alias key", strings.Replace(fixture, "        zero:", "        *changeKey : {}\n        zero:", 1), "key is not a scalar"},
		{"complex key", strings.Replace(fixture, "        zero:", "        ? [a]\n        : {}\n        zero:", 1), "key is not a scalar"},
		{"outgoing alias", strings.Replace(fixture, "        zero:", "        cause: *changeCause\n        zero:", 1), "*changeCause refers to an anchor inside ChangeDocumentAdded"},
		{"outgoing merge", strings.Replace(fixture, "        zero:", "        merged: {<<: *changeCause}\n        zero:", 1), "*changeCause refers to an anchor inside ChangeDocumentAdded"},
		{"anchor on owned key", strings.Replace(strings.Replace(fixture, "    ChangeDocumentKey: {}", "    &ownedKey ChangeDocumentKey: {}", 1), "        zero:", "        name: *ownedKey\n        zero:", 1), "*ownedKey refers to an anchor inside ChangeDocumentKey"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := render([]byte(tc.data), mcpapi.ChangesOutputSchema())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("render: got %v, want %q", err, tc.want)
			}
			err = check([]byte(tc.data), mcpapi.ChangesOutputSchema())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("check: got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRender_AllowsIncomingAndInternalAliases(t *testing.T) {
	out, err := render([]byte(fixture), mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "*changeCause") || strings.Contains(string(out), "&changeCause") {
		t.Fatal("replaced component alias survived")
	}
	if !strings.Contains(string(out), "key: *changeKey") {
		t.Fatal("unrelated incoming alias lost")
	}
}

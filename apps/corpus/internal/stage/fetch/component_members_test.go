package fetch

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadComponentMembers_VerifiesAllBytes(t *testing.T) {
	members := map[string]string{
		"text.json":       `{}`,
		"body.json":       `{}`,
		"provisions.json": `[]`,
		"report.json":     `[]`,
	}
	dir, hash := componentMemberFixture(t, members)
	got, err := readComponentMembers(dir, hash)
	if err != nil || string(got.body) != members["body.json"] {
		t.Fatalf("read members: body %q, error %v", got.body, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "body.json"), []byte(`{"changed":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = readComponentMembers(dir, hash)
	if err == nil || got != (componentMembers{}) {
		t.Fatal("changed body returned a partial result")
	}
	got, err = readComponentMembers(dir, strings.Repeat("0", 64))
	if err == nil || got != (componentMembers{}) {
		t.Fatal("wrong manifest hash returned a partial result")
	}
}

func TestReadComponentMembers_RejectsInvalidJSON(t *testing.T) {
	for _, tc := range []struct{ name, file, data string }{
		{"null body", "body.json", `null`},
		{"missing body", "body.json", ""},
		{"nested duplicate", "text.json", `{"x":[{"a":1,"a":2}]}`},
		{"trailing value", "report.json", `[] []`},
		{"wrong root", "provisions.json", `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members := map[string]string{"text.json": `{}`, "body.json": `{}`, "provisions.json": `[]`, "report.json": `[]`}
			if tc.data == "" {
				delete(members, tc.file)
			} else {
				members[tc.file] = tc.data
			}
			dir, hash := componentMemberFixture(t, members)
			got, err := readComponentMembers(dir, hash)
			if err == nil || got != (componentMembers{}) {
				t.Fatal("invalid member returned a partial result")
			}
		})
	}
}

func componentMemberFixture(t *testing.T, members map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	var manifest strings.Builder
	for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
		data, ok := members[name]
		if !ok {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256([]byte(data)), name)
	}
	data := []byte(manifest.String())
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, fmt.Sprintf("%x", sha256.Sum256(data))
}

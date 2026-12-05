package openapiyaml

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/server/internal/mcpapi"
	"github.com/google/jsonschema-go/jsonschema"
)

func writeFixture(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openapi.yaml")
	err := os.WriteFile(path, []byte(data), 0o640)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func assertFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("file content changed unexpectedly")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

func TestCommand_WritesThenChecks(t *testing.T) {
	path := writeFixture(t, fixture)
	err := Command([]string{"-check", "-file", path}, mcpapi.ChangesOutputSchema())
	if err == nil {
		t.Fatal("check accepted an ungenerated document")
	}
	assertFile(t, path, []byte(fixture))
	err = Command([]string{"-file", path}, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	want, err := render([]byte(fixture), mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, want)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %v", info.Mode().Perm())
	}
	err = Command([]string{"-check", "-file", path}, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatalf("check after write: %v", err)
	}
	err = Command([]string{"-check", "-file", path}, variantConditionChanged())
	if err == nil {
		t.Fatal("check missed a condition-only change")
	}
	assertFile(t, path, want)
}

func TestCommand_FailureLeavesFileIntact(t *testing.T) {
	unknown := mcpapi.ChangesOutputSchema()
	variant(unknown, "document_key").Properties["kind"].Enum = []any{"document_merged"}
	missing := mcpapi.ChangesOutputSchema()
	missing.Properties["items"].Items.OneOf = missing.Properties["items"].Items.OneOf[1:]
	cases := []struct {
		name   string
		data   string
		args   []string
		schema *jsonschema.Schema
	}{
		{"unknown kind", fixture, nil, unknown},
		{"missing kind", fixture, nil, missing},
		{"malformed document", "openapi: [\n", nil, mcpapi.ChangesOutputSchema()},
		{"outgoing alias", fixture + "    Other: {cause: *changeCause}\n", nil, mcpapi.ChangesOutputSchema()},
		{"extra argument", fixture, []string{"extra"}, mcpapi.ChangesOutputSchema()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, tc.data)
			err := Command(append([]string{"-file", path}, tc.args...), tc.schema)
			if err == nil {
				t.Fatal("command accepted invalid input")
			}
			assertFile(t, path, []byte(tc.data))
		})
	}
}

func TestCommand_MissingFile(t *testing.T) {
	err := Command([]string{"-file", filepath.Join(t.TempDir(), "absent.yaml")}, mcpapi.ChangesOutputSchema())
	if err == nil {
		t.Fatal("command accepted a missing file")
	}
}

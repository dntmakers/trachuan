package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadComponentMembers_Canceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readComponentMembersContext(ctx, "unused", "unused"); err != context.Canceled {
		t.Fatalf("expected cancellation: %v", err)
	}
}

func TestReadComponentMembers_VerifiesAllBytes(t *testing.T) {
	members := map[string]string{
		"text.json":       " {\"value\":\"\\u0061\"} ",
		"body.json":       " {\"body\":true} ",
		"provisions.json": " [1, 2] ",
		"report.json":     " [] ",
	}
	dir, hash := componentMemberFixture(t, members)
	got, err := readComponentMembers(dir, hash)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"text.json": got.text, "body.json": got.body, "provisions.json": got.provisions, "report.json": got.report} {
		if !bytes.Equal(data, []byte(members[name])) {
			t.Fatalf("%s: changed bytes %q", name, data)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "body.json"), []byte(`{"changed":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = readComponentMembers(dir, hash)
	if err == nil || !reflect.DeepEqual(got, componentMembers{}) {
		t.Fatal("changed body returned a partial result")
	}
	got, err = readComponentMembers(dir, strings.Repeat("0", 64))
	if err == nil || !reflect.DeepEqual(got, componentMembers{}) {
		t.Fatal("wrong manifest hash returned a partial result")
	}
}

func TestComponentJSON_NestingLimit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		arrays int
		valid  bool
	}{
		{"at limit", 63, true},
		{"one over", 64, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := `{"x":` + strings.Repeat("[", tc.arrays) + `0` + strings.Repeat("]", tc.arrays) + `}`
			if err := validateComponentJSON([]byte(value), '{'); (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			members := map[string]string{"text.json": value, "body.json": `{}`, "provisions.json": `[]`, "report.json": `[]`}
			dir, hash := componentMemberFixture(t, members)
			_, err := readComponentMembers(dir, hash)
			if (err == nil) != tc.valid {
				t.Fatalf("member valid=%v err=%v", tc.valid, err)
			}
		})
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
			if err == nil || !reflect.DeepEqual(got, componentMembers{}) {
				t.Fatal("invalid member returned a partial result")
			}
		})
	}
}

func componentTestBodyInputsHash(t *testing.T, body string) string {
	t.Helper()
	fields, err := detectorObjectMode([]byte(body), true)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(fields["inputs"]))
}

func componentTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func componentMemberFixture(t *testing.T, members map[string]string) (string, string) {
	t.Helper()
	dir := componentTempDir(t)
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

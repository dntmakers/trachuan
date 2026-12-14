package fixture

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"testing"
)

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
	if len(want) != 23 || !reflect.DeepEqual(Candidates(), want) {
		t.Fatalf("got %v, want %v", Candidates(), want)
	}
}

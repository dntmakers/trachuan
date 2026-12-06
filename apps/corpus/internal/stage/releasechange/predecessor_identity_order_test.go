package releasechange

import (
	"fmt"
	"strings"
	"testing"
)

func TestValidateIdentityStream_RelationOriginalOrder(t *testing.T) {
	hash := "sha256:" + strings.Repeat("a", 64)
	header := fmt.Sprintf(`{"schema":1,"bindings":{"rel":"20990101_1","dump_sha256":%q,"build_artifact_sha256":%q,"report_sha256":%q}}`, hash, hash, hash)
	end := `{"key":null,"number":"","in_release":false,"anchor":null}`
	goldenA := fmt.Sprintf(`{"type":"relation","kind":"a","method":"m","source":%s,"target":%s,"count":1}`, end, end)
	goldenB := fmt.Sprintf(`{"type":"relation","kind":"z","method":"m","source":%s,"target":%s,"count":1}`, end, end)
	rawFirst := fmt.Sprintf(`{"type":"relation","kind":"z","method":"m","source":%s,"target":%s,"count":1}`, end, end)
	rawSecond := fmt.Sprintf(`{"type":"relation","method":"m","kind":"a","source":%s,"target":%s,"count":1}`, end, end)
	nonFinal := fmt.Sprintf(`{"type":"relation","kind":"a","count":1,"method":"m","source":%s,"target":%s}`, end, end)
	duplicate := fmt.Sprintf(`{"type":"relation","method":"m","kind":"a","source":%s,"target":%s,"count":2}`, end, end)
	stringCount := fmt.Sprintf(`{"type":"relation","kind":"count\",\\\"count\\\":4","method":"m","source":%s,"target":%s,"count":1}`, end, end)
	for _, tc := range []struct {
		name    string
		lines   []string
		wantErr bool
	}{
		{"golden", []string{goldenA, goldenB}, false},
		{"count must be last", []string{nonFinal}, true},
		{"raw order accepted", []string{rawFirst, rawSecond}, false},
		{"reserialized order rejected", []string{rawSecond, rawFirst}, true},
		{"semantic duplicate", []string{goldenA, duplicate}, true},
		{"count in string", []string{stringCount}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := header + "\n" + strings.Join(tc.lines, "\n") + "\n"
			_, err := ValidateIdentityStream(strings.NewReader(input))
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateIdentityStream error = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}

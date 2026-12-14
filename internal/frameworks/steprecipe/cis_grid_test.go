package steprecipe

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestCISGrid_SealedRecipes(t *testing.T) {
	for _, tc := range []struct {
		id, current string
		prior       []string
	}{
		{"cisbenchawsfoundations-v7-1-0-pdf", "2", []string{"1"}},
		{"cisbenchazurecompute-v2-0-1-pdf", "1", nil},
		{"cisbenchazuredatabase-v2-0-1-pdf", "1", nil},
		{"cisbenchazurefoundations-v7-0-0-pdf", "2", []string{"1"}},
		{"cisbenchgcpfoundation-v5-0-1-pdf", "3", []string{"1", "2"}},
		{"cisbenchocifoundations-v3-1-2-pdf", "2", []string{"1"}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			entry := parse.Default()[tc.id]
			require.Equal(t, tc.current, entry.Revision)
			for _, version := range []int{5, 6, 7} {
				for _, revision := range append(tc.prior, tc.current) {
					b := BindingFor(tc.id, entry)
					b.Revision = revision
					params := NewParseParameters([]Binding{b}, strings.Repeat("1", 64)).Map()
					binding := params["parsers"].([]map[string]any)[0]
					if version > 5 {
						params["ocr_gate"] = version - 5
						params["ocr_waivers"] = 1
						binding["ocr_pages"] = false
					}
					validate := func() error {
						raw, err := json.Marshal(map[string]any{"name": "parse", "version": version, "parameters": params})
						require.NoError(t, err)
						return ValidateParseRecipe(raw)
					}
					require.NoError(t, validate())
					binding["source_sha256"] = strings.Repeat("0", 64)
					require.Error(t, validate())
					binding["source_sha256"] = b.SourceSHA
					if version > 5 {
						for key, value := range map[string]any{"layout": false, "bbox": false, "edition_version": "v9", "edition_code": "other", "ocr_pages": true, "revision": "99", "replacement": 7} {
							original := binding[key]
							binding[key] = value
							require.Error(t, validate(), key)
							binding[key] = original
						}
						require.NoError(t, validate())
					}
				}
			}
		})
	}
}

package steprecipe

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestCISGrid_RejectsStaleParserRevision(t *testing.T) {
	for _, id := range []string{
		"cisbenchgcpfoundation-v5-0-1-pdf",
		"cisbenchawsfoundations-v7-1-0-pdf",
		"cisbenchocifoundations-v3-1-2-pdf",
		"cisbenchazurefoundations-v7-0-0-pdf",
		"cisbenchazureaiml-v1-0-0-pdf",
		"cisbenchazurecompute-v2-0-1-pdf",
		"cisbenchazuredatabase-v2-0-1-pdf",
		"cisbenchazurestorage-v2-0-1-pdf",
	} {
		t.Run(id, func(t *testing.T) {
			table := parse.Default()
			entry := table[id]
			switch entry.Revision {
			case "3":
				entry.Revision = "2"
			case "1":
				entry.Revision = "99"
			default:
				entry.Revision = "1"
			}
			table[id] = entry
			raw, err := json.Marshal(NewParseRecipe([]Binding{BindingFor(id, entry)}, strings.Repeat("1", 64)))
			require.NoError(t, err)
			require.Error(t, ValidateParseRecipeWithTable(raw, table))
		})
	}
}

func TestCISGrid_SealedRecipes(t *testing.T) {
	for _, tc := range []struct {
		id, current string
		prior       []string
	}{
		{"cisbenchawsfoundations-v7-1-0-pdf", "2", []string{"1"}},
		{"cisbenchazureaiml-v1-0-0-pdf", "1", nil},
		{"cisbenchazurecompute-v2-0-1-pdf", "1", nil},
		{"cisbenchazuredatabase-v2-0-1-pdf", "1", nil},
		{"cisbenchazurefoundations-v7-0-0-pdf", "2", []string{"1"}},
		{"cisbenchazurestorage-v2-0-1-pdf", "1", nil},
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
						return ValidateParseRecipeWithTable(raw, parse.Default())
					}
					require.NoError(t, validate())
					binding["source_sha256"] = strings.Repeat("0", 64)
					require.Error(t, validate())
					binding["source_sha256"] = b.SourceSHA
					for key, value := range map[string]any{"layout": false, "bbox": false, "edition_version": "v9", "edition_code": "other", "ocr_pages": true, "revision": "99", "replacement": 7} {
						original, present := binding[key]
						binding[key] = value
						if validate() == nil {
							t.Errorf("v%d revision %s accepted changed %s", version, revision, key)
						}
						if present {
							binding[key] = original
						} else {
							delete(binding, key)
						}
					}
					if version == 5 {
						binding["layout"], binding["bbox"], binding["revision"] = false, false, "99"
						delete(params, "pdf_runtime_sha256")
						if validate() == nil {
							t.Error("accepted disabled extractor and unknown revision")
						}
						binding["layout"], binding["bbox"], binding["revision"] = true, true, revision
						params["pdf_runtime_sha256"] = strings.Repeat("1", 64)
						binding["replacement"], binding["replacement_count"] = 7, 1
						if validate() == nil {
							t.Error("accepted unregistered replacement")
						}
						binding["replacement"], binding["replacement_count"] = 0, 0
					}
					require.NoError(t, validate())
				}
			}
		})
	}
}

func TestCISGrid_V5ControlsBinding(t *testing.T) {
	const id = "cis-controls-8-xlsx"
	b := BindingFor(id, parse.Default()[id])
	for _, revision := range []string{b.Revision, "99"} {
		b.Revision = revision
		raw, err := json.Marshal(NewParseRecipe([]Binding{b}, ""))
		require.NoError(t, err)
		if (ValidateParseRecipeWithTable(raw, parse.Default()) == nil) != (revision == "1") {
			t.Errorf("unexpected Controls revision decision %s", revision)
		}
	}
}

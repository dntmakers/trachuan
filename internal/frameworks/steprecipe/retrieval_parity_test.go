package steprecipe

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecodeRetrieval_AllReaders(t *testing.T) {
	for _, version := range []int{2, 4} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			r, err := DecodeRetrieval([]byte(fourFixture))
			require.NoError(t, err)
			if version == 2 {
				r.Version = 2
				r.Families = nil
				r.Abstention.EntitledThreshold = nil
			}
			r.Source.Release = strings.Repeat("~", 200)
			valid, err := json.Marshal(r)
			require.NoError(t, err)
			_, err = DecodeRetrieval(valid)
			require.NoError(t, err)
			for _, malformed := range []string{
				`null`, `[]`, `{}`, string(valid) + `{}`,
				strings.Replace(string(valid), `"version":`, `"Version":`, 1),
				strings.Replace(string(valid), `"k":`, `"k":60,"k":`, 1),
			} {
				_, err = DecodeRetrieval([]byte(malformed))
				require.Error(t, err)
			}
			for _, tc := range []struct{ path, value string }{
				{"version", `0`}, {"version", `1`}, {"status", `""`}, {"dense_depth", `0`}, {"dense_depth", `49`}, {"lexical_depth", `-1`}, {"lexical_depth", `51`},
				{"rrf.k", `0`}, {"rrf.k", `9223372036854775807`}, {"rrf.dense_weight", `1.7976931348623157e308`}, {"rrf.lexical_weight", `-1`}, {"rrf.lexical_weight", `1`}, {"rrf.routed_lexical_weight", `0.5`},
				{"abstention.threshold", `0.50000000000000001`}, {"abstention.status", `""`}, {"abstention.statistic", `"first-group-best-member-cosine"`}, {"abstention.calibration_sha256", `"` + strings.Repeat("A", 64) + `"`},
				{"source.release", `""`}, {"source.release", `"` + strings.Repeat("a", 201) + `"`}, {"source.release", `"é"`}, {"source.release", `"x\n"`}, {"source.release", `"\u007f"`}, {"source.release", `"\u0000"`}, {"source.release", `4`},
				{"source.recipe_version", `2`}, {"source.recipe_version", `3.0`}, {"source.calibration_sha256", `"` + strings.Repeat("A", 64) + `"`}, {"source.calibration_sha256", `"xyz"`},
				{"version", `true`}, {"version", `3`}, {"version", `5`}, {"version", `null`}, {"version", strconv.Itoa(version) + ".0"}, {"status", `"placeholder"`}, {"status", `"diagnostic"`},
				{"dense_depth", `51`}, {"dense_depth", `50.0`}, {"lexical_depth", `49`}, {"rrf.k", `60.0`}, {"rrf.k", `61`}, {"rrf.invalid", `0`},
				{"rrf.dense_weight", `1.00000000000000001`}, {"rrf.lexical_weight", `0.50000000000000001`}, {"rrf.routed_lexical_weight", `0`}, {"rrf.dense_weight", `true`}, {"rrf.lexical_weight", `"0.5"`},
				{"abstention.threshold", `null`}, {"abstention.threshold", `true`}, {"abstention.threshold", `"1"`}, {"abstention.threshold", `-1.00000000000000001`}, {"abstention.threshold", `2.00000000000000001`}, {"abstention.threshold", `9007199254740993`}, {"abstention.threshold", `1e999`},
				{"abstention.statistic", `"other"`}, {"abstention.status", `"bootstrap-from-law"`}, {"abstention.calibration_sha256", `"bad"`}, {"abstention.calibration_sha256", `null`}, {"abstention.extra", `1`}, {"source.extra", `true`}, {"extra", `false`}, {"abstention.entitled_threshold", `null`},
			} {
				var root map[string]any
				require.NoError(t, json.Unmarshal(valid, &root))
				dst := root
				key, field, nested := strings.Cut(tc.path, ".")
				if nested {
					dst = root[key].(map[string]any)
					key = field
				}
				dst[key] = json.RawMessage(tc.value)
				raw, err := json.Marshal(root)
				require.NoError(t, err)
				_, err = DecodeRetrieval(raw)
				if err == nil {
					t.Errorf("accepted invalid %s (%s)", tc.path, tc.value)
				}
			}
			for _, path := range []string{"version", "status", "dense_depth", "lexical_depth", "rrf", "rrf.k", "rrf.dense_weight", "rrf.lexical_weight", "rrf.routed_lexical_weight", "source", "source.release", "source.recipe_version", "source.calibration_sha256", "abstention", "abstention.threshold", "abstention.statistic", "abstention.status", "abstention.calibration_sha256"} {
				var root map[string]any
				require.NoError(t, json.Unmarshal(valid, &root))
				dst := root
				key, field, nested := strings.Cut(path, ".")
				if nested {
					dst = root[key].(map[string]any)
					key = field
				}
				delete(dst, key)
				raw, err := json.Marshal(root)
				require.NoError(t, err)
				_, err = DecodeRetrieval(raw)
				require.Error(t, err, path)
			}
		})
	}
}

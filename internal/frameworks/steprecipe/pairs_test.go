package steprecipe

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestSharedRecipePairs(t *testing.T) {
	data, err := os.ReadFile("testdata/recipe-pairs.json")
	require.NoError(t, err)
	var cases []struct {
		Snapshot json.RawMessage `json:"snapshot"`
		Parse    json.RawMessage `json:"parse"`
		Valid    bool            `json:"valid"`
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	for _, tc := range cases {
		require.NoError(t, ValidateSnapshotRecipe(tc.Snapshot))
		require.NoError(t, ValidateParseRecipeWithTable(tc.Parse, parse.Default()))
		var s, p struct {
			Version int `json:"version"`
		}
		require.NoError(t, json.Unmarshal(tc.Snapshot, &s))
		require.NoError(t, json.Unmarshal(tc.Parse, &p))
		require.Equal(t, tc.Valid, ValidPair(s.Version, p.Version))
	}
}

func TestRecipeVersionsRejectInvalidUnicode(t *testing.T) {
	data, err := os.ReadFile("testdata/recipe-pairs.json")
	require.NoError(t, err)
	var cases []struct {
		Parse json.RawMessage `json:"parse"`
		Valid bool            `json:"valid"`
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	for _, tc := range cases {
		if !tc.Valid {
			continue
		}
		compact, err := json.Marshal(tc.Parse)
		require.NoError(t, err)
		for _, value := range []string{string([]byte{'"', 0xff, '"'}), `"\ud800"`, `"\udc00"`} {
			changed := strings.Replace(string(compact), `"revision":"1"`, `"revision":`+value, 1)
			require.NotEqual(t, string(compact), changed)
			require.Error(t, ValidateParseRecipeWithTable([]byte(changed), parse.Default()))
		}
		changed := strings.Replace(string(compact), `"revision":"1"`, `"revision":"😀"`, 1)
		require.NotEqual(t, string(compact), changed)
		_, err = CanonicalJSON([]byte(changed))
		require.NoError(t, err)
		var version struct {
			Version int `json:"version"`
		}
		require.NoError(t, json.Unmarshal(tc.Parse, &version))
		if version.Version == 5 {
			require.NoError(t, ValidateParseRecipeWithTable([]byte(changed), parse.Default()))
		} else {
			require.Error(t, ValidateParseRecipeWithTable([]byte(changed), parse.Default()))
		}
	}
}

package releaserow

import (
	"encoding/json"
	"os"
	"testing"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestRelease_ChecksTheWholeCombination(t *testing.T) {
	data, err := os.ReadFile("../steprecipe/testdata/release-combinations.json")
	require.NoError(t, err)
	var cases []struct {
		Name string `json:"name"`
		steprecipe.Combination
		Valid bool `json:"valid"`
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	require.NotEmpty(t, cases)
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			steps := [5]steprecipe.Step{
				{Name: "snapshot", Version: tc.Snapshot},
				{Name: "parse", Version: tc.Parse, Parameters: map[string]any{"schema": tc.Record}},
			}
			err := validateCombination(tc.Schema, steps)
			if tc.Valid {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, ErrSteps)
		})
	}
	require.ErrorIs(t, validateCombination(2, [5]steprecipe.Step{}), ErrSteps)
}

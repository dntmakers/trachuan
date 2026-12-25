//go:build integration

package serve

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetrievalTwo_Replay(t *testing.T) {
	e, _ := buildFixtureWithCases(t, false, false, true)
	record := calibrationRecord(t, e)
	h := sha256.New()
	enc := json.NewEncoder(h)
	require.NoError(t, enc.Encode(record))
	for _, caller := range []Caller{fakeCaller(), fakeCaller("fw-alpha"), fakeCaller("*")} {
		for _, q := range []string{"fw-alpha A-1", "explain fw-alpha A-1?", "quartz", "nebula"} {
			for _, filters := range []map[string][]string{nil, {"frameworks": {"fw-alpha"}}} {
				r := Request{Query: q, Limit: 2, Filters: filters}
				for pages := 0; ; pages++ {
					require.Less(t, pages, 20)
					resp, err := e.Search(t.Context(), r, caller)
					require.NoError(t, err)
					require.NoError(t, enc.Encode(resp))
					if resp.NextCursor == "" {
						break
					}
					r.Cursor = resp.NextCursor
				}
			}
		}
	}
	require.Equal(t, "205219a52f623dbe3753e329155ef6aacd58a75c41230167735d51541e57f11e", fmt.Sprintf("%x", h.Sum(nil)))
}

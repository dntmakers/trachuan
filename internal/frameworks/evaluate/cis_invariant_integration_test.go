//go:build integration

package evaluate

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_PublicProjectionMutation(t *testing.T) {
	ctx := context.Background()
	baseConn, req := cisAccessFixture(t)
	req.Cases = append(req.Cases, GoldenCase{ID: "search", Question: "needle", Code: "cisbenchgcpfoundation", Version: "v5.0.1", Target: "fw:cisbenchgcpfoundation:v5.0.1#1.1", Access: "licensed", Adjudication: "unverified"})
	key := []byte(strings.Repeat("k", 32))
	base, closeBase, err := fixtureOpener(ctx, baseConn, key)
	require.NoError(t, err)
	defer closeBase()
	caller := serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == "cisbenchawsfoundations" }}
	ordered, err := base.Search(ctx, serve.Request{Query: "needle", Limit: 8}, caller)
	require.NoError(t, err)
	require.Greater(t, len(ordered.Hits), 1)
	var handles []string
	for _, hit := range ordered.Hits {
		handles = append(handles, hit.Handle)
	}
	require.Contains(t, handles, "fw:cisbenchgcpfoundation:v5.0.1#1.1")
	require.Contains(t, handles, "fw:cisbenchawsfoundations:v7.1.0#1.1")
	before, err := observe(ctx, base, req, caller)
	require.NoError(t, err)
	fullBefore, err := observe(ctx, base, req, fullCaller())
	require.NoError(t, err)
	for _, class := range privateClasses() {
		t.Run(class, func(t *testing.T) {
			changedConn, _ := cisAccessFixture(t)
			require.NoError(t, mutateClass(ctx, changedConn, caller, class))
			changed, closeChanged, openErr := fixtureOpener(ctx, changedConn, key)
			require.NoError(t, openErr)
			defer closeChanged()
			after, observeErr := observe(ctx, changed, req, caller)
			require.NoError(t, observeErr)
			require.Empty(t, comparisonFailures(before, after))
			fullAfter, observeErr := observe(ctx, changed, req, fullCaller())
			require.NoError(t, observeErr)
			require.NotEmpty(t, comparisonFailures(fullBefore, fullAfter))
		})
	}
}

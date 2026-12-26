//go:build integration

package releasecheck

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"github.com/stretchr/testify/require"
)

func TestCheckFrameworksDatabase_SchemaThreeOutputIsUnchangedByBodyBlocks(t *testing.T) {
	const want = `{"status":"ok","search_hits":1,"read_items":1,"mapping_handle_checks":3,"mapping_pair_checks":1,"edge_kinds_present":0}`
	admin, db, name := frameworkSmokeFixtureVersion(t, 3, "ocr")
	check := func() (string, error) {
		client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
		report, err := checkFrameworksDatabase(t.Context(), db, name, client, parse.Default())
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(report)
		require.NoError(t, err)
		return string(raw), nil
	}
	_, err := check()
	require.Error(t, err)
	require.NotContains(t, strings.ToLower(err.Error()), "block")
	snapshot, parsed := rowfixture.SchemaThreeSteps(parse.Default())
	_, err = admin.Exec(t.Context(), `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2`, snapshot, parsed)
	require.NoError(t, err)
	unmarked, err := check()
	require.NoError(t, err)
	require.Equal(t, want, unmarked)
	_, err = admin.Exec(t.Context(), rowfixture.MarkBodies)
	require.NoError(t, err)
	marked, err := check()
	require.NoError(t, err)
	require.Equal(t, want, marked)
}

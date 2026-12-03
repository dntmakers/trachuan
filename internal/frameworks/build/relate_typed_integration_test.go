//go:build integration

package build

import (
	"context"
	"path/filepath"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"github.com/stretchr/testify/require"
)

func TestRelate_AllThreeKindsEndToEndPostgreSQL(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	target := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
	staleTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix stale target quote suffix.")
	staleTarget.Document.BaselineServed = true

	env := setupTypedRelateEnv(t, typedRelateConfig{
		reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
		knowledgeYAML: syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, target) +
			syntheticKnowledgeEntryYAML("law-link-stale", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "stale target quote", cisSHA, staleTarget),
		lawTargets: []lawinput.ProjectedTarget{target, staleTarget},
	})
	runStepsUpTo(t, env, []string{"snapshot", "parse", "relate", "chunk", "embed"})

	frozen, err := readSnapshotParseInputs(env.base, nil)
	require.NoError(t, err)
	frozen.ocr = &fakeCapture{}
	d, err := readDatabaseInputs(env.base, frozen)
	require.NoError(t, err)
	require.Len(t, d.edges, 5)
	require.Len(t, d.lawReleases, 1)

	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, env.base, "20990101", d, fakeEmbedder{}))
	require.NoError(t, schema.CheckSchema(ctx, conn, 2))

	var lawBasisRel string
	require.NoError(t, conn.QueryRow(ctx, `SELECT rel FROM mapping_law_basis WHERE country='vn'`).Scan(&lawBasisRel))
	require.Equal(t, "20990101", lawBasisRel)

	var withinCount, crossCount, lawCount int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='within_version'),count(*) FILTER (WHERE kind='cross_version'),count(*) FILTER (WHERE kind='control_law') FROM control_mapping`).Scan(&withinCount, &crossCount, &lawCount))
	require.Equal(t, []int{2, 2, 1}, []int{withinCount, crossCount, lawCount})

	var olirEvidence, lawEvidence string
	var olirDeps, lawDeps []int64
	var olirSource, lawSource *string
	require.NoError(t, conn.QueryRow(ctx, `SELECT e.evidence,e.licensed_version_ids,e.text_source FROM mapping_evidence e JOIN control_mapping m ON m.id=e.mapping_id WHERE m.source='nist-olir'`).Scan(&olirEvidence, &olirDeps, &olirSource))
	require.Equal(t, "OLIR workbook note", olirEvidence)
	require.Len(t, olirDeps, 1)
	require.Nil(t, olirSource)

	require.NoError(t, conn.QueryRow(ctx, `SELECT e.evidence,e.licensed_version_ids,e.text_source FROM mapping_evidence e JOIN control_mapping m ON m.id=e.mapping_id WHERE m.kind='control_law'`).Scan(&lawEvidence, &lawDeps, &lawSource))
	require.Equal(t, lawQuote, lawEvidence)
	require.Empty(t, lawDeps)
	require.Nil(t, lawSource)

	var staleDetail string
	require.NoError(t, conn.QueryRow(ctx, `SELECT detail FROM quality_gap WHERE kind='knowledge_stale' AND subject='law-link-stale'`).Scan(&staleDetail))
	require.Equal(t, "1:2", staleDetail)

	var unresCount int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM quality_gap WHERE kind='mapping_unresolved'`).Scan(&unresCount))
	require.Equal(t, 1, unresCount)
	require.FileExists(t, filepath.Join(env.base, "relate/knowledge-report.json"))
}

package serve

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectionGuard_EvidenceAndSourceReadsRequireReadableSets(t *testing.T) {
	classes := map[string]relationClass{"mapping_evidence": textRelation, "source_file": textRelation, "control_text": textRelation, "control": publicRelation}
	for _, sql := range []string{mappingEvidenceSQL, mappingEvidenceProvenanceSQL, statusSourcesSQL, readTextSQL} {
		read := queryRead{sql: sql, versions: []int64{3}, hasVersions: true}
		require.NoError(t, checkProjection([]queryRead{read}, classes, []int64{3}))
		require.Error(t, checkProjection([]queryRead{read}, classes, nil))
		read.versions = []int64{}
		require.NoError(t, checkProjection([]queryRead{read}, classes, nil))
		read.hasVersions = false
		require.Error(t, checkProjection([]queryRead{read}, classes, nil))
	}
}

func TestEvidenceSQL_ReadsProvenanceOnlyFromSchemaTwo(t *testing.T) {
	require.Equal(t, mappingEvidenceSQL, evidenceSQLFor(1))
	require.NotContains(t, evidenceSQLFor(1), "text_source")
	require.Equal(t, mappingEvidenceProvenanceSQL, evidenceSQLFor(2))
}

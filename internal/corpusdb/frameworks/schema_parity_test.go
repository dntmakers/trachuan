package frameworks

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

const schemaParityScript = `import json,sys
sys.path.insert(0,sys.argv[1])
sys.path.insert(0,sys.argv[2])
from frameworks_dump import FACTS
from frameworks_release import SCHEMA_SHA256
from updater.deploy_frameworks_verify import SCHEMA_VERSIONS
print(json.dumps({'signer':{str(k):v for k,v in SCHEMA_SHA256.items()},'host':list(SCHEMA_VERSIONS),
 'facts':{str(k):v for k,v in FACTS.items()}}))
`

func TestSchemaVersions_MatchSignerDumpAndHostValidators(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	output, err := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", schemaParityScript,
		filepath.Join(root, "deploy", "github"), filepath.Join(root, "deploy", "host")).Output()
	require.NoError(t, err)
	var validators struct {
		Signer map[string]string   `json:"signer"`
		Host   []int               `json:"host"`
		Facts  map[string][]string `json:"facts"`
	}
	require.NoError(t, json.Unmarshal(output, &validators))
	want, facts := map[string]string{}, map[string][]string{}
	signed := SupportedSchemaVersions()
	for _, version := range signed {
		hash, hashErr := SchemaSHA256(version, 1024)
		require.NoError(t, hashErr)
		want[strconv.Itoa(version)] = hash
		facts[strconv.Itoa(version)], hashErr = schemaFacts(version)
		require.NoError(t, hashErr)
	}
	require.Equal(t, want, validators.Signer)
	require.Equal(t, facts, validators.Facts)
	require.Equal(t, signed, validators.Host)
	require.Equal(t, "b23a9a9635b510c24a9ec23bcc28249d069d3e6b0d3b864e6f0a3712ad8ea351", validators.Signer["2"])
	require.Equal(t, "766c367768bbca7716dc385000b5ed219234d0c1e541e47c2e1a44ea13827fd0", validators.Signer["3"])
}

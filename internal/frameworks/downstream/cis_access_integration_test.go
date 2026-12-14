//go:build integration

package downstream_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/export"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_DownstreamPrivateMutation(t *testing.T) {
	conn := openSchemaDB(t, 2)
	seedFullSchema2(t, conn, syntheticSeedOptions{})
	before, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	previous := before
	previous.Header.Rel = "20990101"
	beforeChanges, err := downstream.Compare(&previous, before)
	require.NoError(t, err)

	_, err = conn.Exec(context.Background(), `
 UPDATE control_text SET title_original='changed private title',body=repeat('changed private body ',100),notes=ARRAY['changed note'],tables=ARRAY['changed table'] WHERE control_id IN (6,7);
 UPDATE mapping_evidence SET evidence='changed private evidence' WHERE mapping_id IN (3,4);`)
	require.NoError(t, err)
	after, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	afterChanges, err := downstream.Compare(&previous, after)
	require.NoError(t, err)
	var beforeIdentity, afterIdentity, beforeDiff, afterDiff bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&beforeIdentity, before))
	require.NoError(t, downstream.WriteIdentity(&afterIdentity, after))
	require.NoError(t, downstream.WriteChanges(&beforeDiff, beforeChanges))
	require.NoError(t, downstream.WriteChanges(&afterDiff, afterChanges))
	require.True(t, bytes.Equal(beforeIdentity.Bytes(), afterIdentity.Bytes()), "identity changed")
	require.True(t, bytes.Equal(beforeDiff.Bytes(), afterDiff.Bytes()), "changes changed")
	manifest := func(identity, changes []byte, previous *downstream.PreviousRelease) []byte {
		identityHash, changesHash := sha256.Sum256(identity), sha256.Sum256(changes)
		raw, manifestErr := export.MarshalManifest(export.ExportManifest{
			Kind: export.ManifestKind, Version: export.ManifestVersion, CorpusKind: export.CorpusKind,
			Rel: "20990102", Previous: previous,
			Files: map[string]export.FileDigest{
				export.IdentityFilename: {SHA256: fmt.Sprintf("%x", identityHash), Size: int64(len(identity))},
				export.ChangesFilename:  {SHA256: fmt.Sprintf("%x", changesHash), Size: int64(len(changes))},
			},
		})
		require.NoError(t, manifestErr)
		return raw
	}
	beforeManifest := manifest(beforeIdentity.Bytes(), beforeDiff.Bytes(), beforeChanges.Header.Previous)
	afterManifest := manifest(afterIdentity.Bytes(), afterDiff.Bytes(), afterChanges.Header.Previous)
	require.True(t, bytes.Equal(beforeManifest, afterManifest), "export manifest changed")
}

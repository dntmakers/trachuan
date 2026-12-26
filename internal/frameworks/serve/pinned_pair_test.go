package serve

import (
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

func TestPinnedPair_AcceptsOnlyBothPinnedHashes(t *testing.T) {
	reference, candidate := testfixture.ListedPairs(t)
	first := reference.Hashes()
	sharedQuery := embedding.PairHashes{Document: candidate.Hashes().Document, Query: first.Query}
	sharedDocument := embedding.PairHashes{Document: first.Document, Query: candidate.Hashes().Query}
	registry := testfixture.RegistryOf(t, 0, 1, first, sharedQuery, sharedDocument)
	for _, tc := range []struct {
		name string
		pin  PinnedPair
		want embedding.PairHashes
	}{{"service", PinService(registry), first}, {"writer", PinWriter(registry), sharedQuery}} {
		t.Run(tc.name, func(t *testing.T) {
			for _, stored := range []embedding.PairHashes{first, sharedQuery, sharedDocument, candidate.Hashes(), {}} {
				require.Equal(t, stored == tc.want, tc.pin.accepts(stored), stored)
			}
		})
	}
}

func TestPinnedPair_UnsetAcceptsNothing(t *testing.T) {
	reference, _ := testfixture.ListedPairs(t)
	for name, pin := range map[string]PinnedPair{"zero": {}, "no service registry": PinService(nil), "no writer registry": PinWriter(nil)} {
		require.False(t, pin.accepts(embedding.PairHashes{}), name)
		require.False(t, pin.accepts(reference.Hashes()), name)
	}
	require.False(t, PinService(&embedding.Registry{}).accepts(reference.Hashes()))
}

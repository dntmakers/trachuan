//go:build integration

package serve

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestSearch_ReducedCallerNeverTouchesLicensedBodyPartitions(t *testing.T) {
	e, trace := buildFixture(t, false)
	ctx := context.Background()
	r := Request{Query: "quartz", Limit: 50}
	reduced, err := e.Search(ctx, r, fakeCaller())
	require.NoError(t, err)
	full, err := e.Search(ctx, r, fakeCaller("*"))
	require.NoError(t, err)
	require.NotEmpty(t, full.Hits)
	for _, v := range e.versions {
		if v.info.Access == "licensed" {
			e.partitions[v.id].body = indexPartition{}
		}
	}
	trace.reset()
	after, err := e.Search(ctx, r, fakeCaller())
	require.NoError(t, err)
	require.Equal(t, responseBytes(t, reduced, nil), responseBytes(t, after, nil))
	trace.assertProjection(t, e.project(fakeCaller()).readable)
	_, err = e.Search(ctx, r, fakeCaller("*"))
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestOpen_LoadsEveryPartitionWithoutPrivateText(t *testing.T) {
	e, trace := buildOperationsFixture(t, false)
	trace.reset()
	reopened, err := Open(context.WithValue(context.Background(), openingTraceKey{}, true), e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.NoError(t, err)
	require.Len(t, trace.snapshot(), 11)
	trace.assertProjection(t, nil)
	for _, v := range reopened.versions {
		part := reopened.partitions[v.id]
		require.NotEmpty(t, part.controls)
		require.NotEmpty(t, part.body.chunks)
		require.NotEmpty(t, part.public.chunks)
		for _, index := range []indexPartition{part.body, part.public} {
			for _, chunk := range index.chunks {
				require.NotEmpty(t, chunk.postings)
				require.Nil(t, chunk.localPostings)
			}
		}
	}
	require.Equal(t, 206, reopened.partitions[2].citations["A-1"].mappings)
	require.Equal(t, Counts{Controls: 4, EdgesResolved: 205}, reopened.partitions[2].counts)
	require.Equal(t, Counts{Controls: 4, EdgesResolved: 1}, reopened.partitions[3].counts)
	require.Equal(t, Counts{Controls: 4, EdgesUnresolved: 1}, reopened.partitions[4].counts)
}

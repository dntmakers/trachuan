//go:build integration

package serve

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/stretchr/testify/require"
)

func TestOpen_RejectsIncompletePostingStream(t *testing.T) {
	e, _ := buildFixture(t, false)
	for _, tc := range []struct{ name, sql string }{
		{"whole version", `DELETE FROM public_posting WHERE version_id=3`},
		{"one chunk", `DELETE FROM body_posting WHERE chunk_id=1`},
		{"wrong length", `UPDATE public_chunk SET token_count=2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.db.Exec(t.Context(), partitionBoundaryFixtureSQL+";"+tc.sql)
			require.NoError(t, err)
			loaded, err := Open(t.Context(), e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
			require.ErrorIs(t, err, ErrUnavailable)
			require.Nil(t, loaded)
		})
	}
}

func TestLoadPartitions_PublicEncodings(t *testing.T) {
	e, _ := buildFixture(t, false)
	_, err := e.db.Exec(t.Context(), partitionBoundaryFixtureSQL+`;
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
 VALUES(2,3,2,'B','B','control','Invented safeguard',''),(3,4,1,'C','C','control','Invented safeguard','');
 DELETE FROM public_posting;
 UPDATE public_chunk SET token_count=4;
 INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding)
 SELECT id,version_id,id,'Invented safeguard',repeat('a',64),id-1,array_prepend(1::real,array_fill(0::real,ARRAY[1023]))::vector
 FROM control WHERE id>1;
 INSERT INTO public_posting VALUES(4,3,'alpha',1),(4,3,'invented5584',1),(3,2,'invented2798',1),
 (3,1,'alpha',2),(3,1,'invented5584',1),(3,1,'invented2798',1)`)
	require.NoError(t, err)
	require.Equal(t, lexical.Dimension("invented2798", e.lexical), lexical.Dimension("invented5584", e.lexical))
	shared := lexical.Stats{N: 3, TotalTokens: 7, AvgDL: 7.0 / 3, DF: map[string]int64{"alpha": 2, "invented2798": 2, "invented5584": 2}}
	first := lexical.Stats{N: 2, TotalTokens: 5, AvgDL: 2.5, DF: map[string]int64{"alpha": 1, "invented2798": 2, "invented5584": 1}}
	last := lexical.Stats{N: 1, TotalTokens: 2, AvgDL: 2, DF: map[string]int64{"alpha": 1, "invented5584": 1}}
	for _, version := range []int{2, 4} {
		loaded := &Engine{db: e.db, versions: e.versions, lexical: e.lexical, recipe: recipe{Version: version}}
		require.NoError(t, loaded.loadPartitions(t.Context()))
		for _, tc := range []struct {
			versionID, id int64
			text          string
			local         lexical.Stats
		}{
			{3, 1, "alpha alpha invented2798 invented5584", first},
			{3, 2, "invented2798", first},
			{4, 3, "alpha invented5584", last},
		} {
			chunk := loaded.partitions[tc.versionID].public.chunks[tc.id]
			want, encodeErr := lexical.Document(tc.text, shared, e.lexical)
			require.NoError(t, encodeErr)
			require.Equal(t, want, chunk.postings)
			if version == 2 {
				require.Nil(t, chunk.localPostings)
				continue
			}
			local, localErr := lexical.Document(tc.text, tc.local, e.lexical)
			require.NoError(t, localErr)
			require.Equal(t, local, chunk.localPostings)
		}
		body := loaded.partitions[3].body.chunks[1]
		want, encodeErr := lexical.Document("alpha", lexical.Stats{N: 10, AvgDL: 1, DF: map[string]int64{"alpha": 5}}, e.lexical)
		require.NoError(t, encodeErr)
		require.Equal(t, want, body.postings)
		require.Nil(t, body.localPostings)
	}
}

func postingMemoryFixture(t *testing.T) *Engine {
	t.Helper()
	e, _ := buildFixture(t, false)
	_, err := e.db.Exec(t.Context(), partitionBoundaryFixtureSQL+`;
 DELETE FROM body_posting; DELETE FROM body_chunk; DELETE FROM public_posting; DELETE FROM public_chunk;
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
 VALUES(2,4,1,'B','B','control','Invented safeguard','');
 INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding)
 SELECT id,version_id,id,1,'Invented body',repeat('a',64),64,array_prepend(1::real,array_fill(0::real,ARRAY[1023]))::vector FROM control;
 INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding)
 SELECT id,version_id,control_id,content,input_sha256,token_count,embedding FROM body_chunk;
 INSERT INTO body_posting SELECT version_id,id,version_id||repeat('x',500)||n,1 FROM control CROSS JOIN generate_series(1,64) n;
 INSERT INTO public_posting SELECT version_id,chunk_id,token,tf FROM body_posting`)
	require.NoError(t, err)
	return e
}

func TestOpen_CountsRetainedVectorsAgainstLaterScratch(t *testing.T) {
	e := postingMemoryFixture(t)
	_, err := e.db.Exec(t.Context(), `DELETE FROM body_posting; DELETE FROM body_chunk`)
	require.NoError(t, err)
	open := func(limit int64) (*Engine, error) {
		return openWithPartitionLimit(t.Context(), e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key}, limit)
	}
	populate := func(first, second int) {
		t.Helper()
		_, execErr := e.db.Exec(t.Context(), `DELETE FROM public_posting; DELETE FROM public_chunk`)
		require.NoError(t, execErr)
		_, execErr = e.db.Exec(t.Context(), `INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding)
 SELECT id,version_id,id,'Invented safeguard',repeat('a',64),n,array_prepend(1::real,array_fill(0::real,ARRAY[1023]))::vector
 FROM control JOIN (VALUES (3,$1::integer),(4,$2::integer)) terms(version_id,n) USING (version_id) WHERE n>0`, first, second)
		require.NoError(t, execErr)
		_, execErr = e.db.Exec(t.Context(), `INSERT INTO public_posting SELECT version_id,id,version_id||repeat('x',500)||n,1
 FROM public_chunk CROSS JOIN LATERAL generate_series(1,token_count) n`)
		require.NoError(t, execErr)
	}
	populate(1, 64)
	lo, hi := int64(1), int64(136<<10)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if _, openErr := open(mid); openErr != nil {
			require.ErrorIs(t, openErr, ErrUnavailable)
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for _, sizes := range [][2]int{{64, 0}, {0, 64}, {1, 64}, {64, 1}} {
		populate(sizes[0], sizes[1])
		_, openErr := open(lo)
		require.NoError(t, openErr)
	}
	populate(64, 64)
	loaded, err := open(lo)
	require.ErrorIs(t, err, ErrUnavailable)
	require.Nil(t, loaded)
	_, err = open(136 << 10)
	require.NoError(t, err)
}

func TestLoadPartitions_ReleasesScratchBetweenVersions(t *testing.T) {
	e := postingMemoryFixture(t)
	var retained int64
	for _, version := range []int{2, 4} {
		load := func(limit int64) (*Engine, error) {
			loaded := &Engine{db: e.db, versions: e.versions, lexical: e.lexical, recipe: recipe{Version: version}, partitionLimit: limit}
			return loaded, loaded.loadPartitions(t.Context())
		}
		_, err := load(64 << 10)
		require.ErrorIs(t, err, ErrUnavailable)
		loaded, loadErr := load(136 << 10)
		require.NoError(t, loadErr)
		require.Less(t, loaded.partitionBytes, int64(16<<10))
		if version == 2 {
			retained = loaded.partitionBytes
		} else {
			require.GreaterOrEqual(t, loaded.partitionBytes-retained, int64(2*64*8))
		}
		for _, id := range []int64{3, 4} {
			require.NotEmpty(t, loaded.partitions[id].body.chunks[id-2].postings)
			require.NotEmpty(t, loaded.partitions[id].public.chunks[id-2].postings)
		}
	}
}

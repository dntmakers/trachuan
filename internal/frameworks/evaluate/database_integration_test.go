//go:build integration

package evaluate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestMutation_RealEngineProjectionAndPositiveControls(t *testing.T) {
	ctx := context.Background()
	conn, req := evaluationFixture(t)
	require.NoError(t, verifyRestored(ctx, conn, req))
	key := []byte(strings.Repeat("k", 32))
	before, closeBefore, err := fixtureOpener(ctx, conn, key)
	require.NoError(t, err)
	a, err := observe(ctx, before, req, freeCaller())
	require.NoError(t, err)
	full, err := observe(ctx, before, req, fullCaller())
	require.NoError(t, err)
	calibration, err := build.CalibrateCases(ctx, before, req.Cases, req.CaseFileSHA256)
	require.NoError(t, err)
	closeBefore()
	for _, class := range privateClasses() {
		require.NoError(t, mutateClass(ctx, conn, freeCaller(), class))
	}
	after, closeAfter, err := fixtureOpener(ctx, conn, key)
	require.NoError(t, err)
	defer closeAfter()
	b, err := observe(ctx, after, req, freeCaller())
	require.NoError(t, err)
	fullAfter, err := observe(ctx, after, req, fullCaller())
	require.NoError(t, err)
	result := compareInvariant("free-only", a, b, full, fullAfter)
	require.True(t, result.Pass, "invariant failed: %+v", result.Failures)
	recalibration, err := build.CalibrateCases(ctx, after, req.Cases, req.CaseFileSHA256)
	require.NoError(t, err)
	require.Equal(t, calibration.Threshold, recalibration.Threshold)
	var evidence, gaps int
	require.NoError(t, conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM mapping_evidence),(SELECT count(*) FROM quality_gap WHERE class='text')`).Scan(&evidence, &gaps))
	require.Equal(t, 3, evidence)
	require.Equal(t, 3, gaps)
	var public string
	require.NoError(t, conn.QueryRow(ctx, `SELECT content FROM public_chunk LIMIT 1`).Scan(&public))
	require.Equal(t, "public", public)
}

func TestMutation_AllThreeEdgeKindsPreservesControlLawEvidence(t *testing.T) {
	ctx := context.Background()
	conn, _ := evaluationFixture(t)
	_, err := conn.Exec(ctx, `
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(10,1,2,'B','B','control','Our second title','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(10,'Invented publisher title B','Invented body B','{}','{}');
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 DELETE FROM control_mapping WHERE id IN (1,4);
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
  VALUES(1,'control_law','fw-alpha','1','A','vn','vn:vbpl:1','dieu-5','related','reviewed-knowledge',1,true),
        (3,'control_law','fw-gamma','1','A','vn','vn:vbpl:2','dieu-6','related','reviewed-knowledge',4,true);
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
  VALUES(1,'control_law','Verified Vietnamese law quote.','{}',NULL),
        (2,'cross_version','Pre-existing licensed evidence','{2}',NULL);
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
  VALUES(5,'within_version','fw-alpha','1','A','fw-alpha','1','B','related','invented',1,1,true),
        (20,'cross_version','fw-gamma','1','A','fw-beta','1','A','related','invented',4,3,true);`)
	require.NoError(t, err)

	require.NoError(t, mutateClass(ctx, conn, freeCaller(), "mapping_evidence"))

	var totalEvidence int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM mapping_evidence`).Scan(&totalEvidence))
	require.Equal(t, 4, totalEvidence)

	var lawKind, lawEvidence string
	var lawDeps []int64
	var lawTextSource *string
	require.NoError(t, conn.QueryRow(ctx, `SELECT kind,evidence,licensed_version_ids,text_source FROM mapping_evidence WHERE mapping_id=1`).Scan(&lawKind, &lawEvidence, &lawDeps, &lawTextSource))
	require.Equal(t, "control_law", lawKind)
	require.Equal(t, "Verified Vietnamese law quote.", lawEvidence)
	require.Empty(t, lawDeps)
	require.Nil(t, lawTextSource)

	var unseededLawCount int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM mapping_evidence WHERE mapping_id=3`).Scan(&unseededLawCount))
	require.Zero(t, unseededLawCount)

	for _, tc := range []struct {
		id       int
		kind     string
		evidence string
		deps     []int64
	}{
		{2, "cross_version", "Invariant replacement evidence", []int64{2}},
		{5, "within_version", "Invariant added evidence", []int64{1}},
		{20, "cross_version", "Invariant added evidence", []int64{4}},
	} {
		var kind, evidence string
		var deps []int64
		require.NoError(t, conn.QueryRow(ctx, `SELECT kind,evidence,licensed_version_ids FROM mapping_evidence WHERE mapping_id=$1`, tc.id).Scan(&kind, &evidence, &deps))
		require.Equal(t, tc.kind, kind)
		require.Equal(t, tc.evidence, evidence)
		require.Equal(t, tc.deps, deps)
	}
}

func TestInvariant_MixedCallersUseFrameworkCodes(t *testing.T) {
	ctx := context.Background()
	conn, req := evaluationFixture(t)
	key := []byte(strings.Repeat("k", 32))
	base, closeEngine, err := fixtureOpener(ctx, conn, key)
	require.NoError(t, err)
	defer closeEngine()
	status, err := base.CorpusStatus(ctx, serve.StatusRequest{}, fullCaller())
	require.NoError(t, err)
	var clones atomic.Int32
	restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		require.True(t, temporary)
		clones.Add(1)
		copyConn, _ := evaluationFixture(t)
		return use(ctx, copyConn)
	}
	result := checkInvariant(ctx, req, base, invariantCopies{restore: restore, open: fixtureOpener, mutate: mutateClass}, key, status)
	require.True(t, result.Pass, "invariant failed: %+v", result.Callers)
	require.Equal(t, "evaluated", result.MixedCoverage)
	require.EqualValues(t, 3, clones.Load())
	require.Equal(t, []string{"free-only", "fw-alpha", "fw-gamma"}, []string{result.Callers[0].Caller, result.Callers[1].Caller, result.Callers[2].Caller})
	before, err := observe(ctx, base, req, freeCaller())
	require.NoError(t, err)
	for _, o := range before {
		require.False(t, bytes.Contains(o.Value, []byte("Invented publisher title fw-alpha")))
		require.False(t, bytes.Contains(o.Value, []byte("Invented publisher title fw-gamma")))
	}
}

func TestInvariant_AttributesRealEngineLeakStages(t *testing.T) {
	ctx := context.Background()
	conn, req := evaluationFixture(t)
	key := []byte(strings.Repeat("k", 32))
	opens := func(ctx context.Context, conn *pgx.Conn, key []byte) (Engine, func(), error) {
		engine, closeEngine, err := fixtureOpener(ctx, conn, key)
		if err != nil {
			return nil, nil, err
		}
		return chunkCountLeakEngine{Engine: engine, conn: conn, mu: &sync.Mutex{}}, closeEngine, nil
	}
	base, closeEngine, err := opens(ctx, conn, key)
	require.NoError(t, err)
	defer closeEngine()
	status, err := base.CorpusStatus(ctx, serve.StatusRequest{}, fullCaller())
	require.NoError(t, err)
	var clones atomic.Int32
	restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		require.True(t, temporary)
		clones.Add(1)
		copyConn, _ := evaluationFixture(t)
		return use(ctx, copyConn)
	}
	result := checkInvariant(ctx, req, base, invariantCopies{restore: restore, open: opens, mutate: mutateClass}, key, status)
	require.False(t, result.Pass)
	require.EqualValues(t, 3, clones.Load())
	for _, caller := range result.Callers {
		require.False(t, caller.Classes["body_index"].Pass)
		require.True(t, caller.Classes["body_index"].PositiveControl)
		require.NotEmpty(t, caller.Failures)
		for _, failure := range caller.Failures {
			require.Contains(t, []string{"body_index", "mapping_evidence", "text_gaps", "source_files"}, failure.Class)
			require.Equal(t, "corpus_status", failure.Operation)
			require.NotEmpty(t, failure.Cause.GoType)
		}
	}
}

func TestRestored_InvokesInspectRestoredAndPreservesStaticErrors(t *testing.T) {
	ctx := context.Background()
	conn, req := evaluationFixture(t)
	restore := func(ctx context.Context, _ build.DatabaseRequest, suffix string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		if temporary {
			copyConn, _ := evaluationFixture(t)
			return use(ctx, copyConn)
		}
		require.Equal(t, "_eval", suffix)
		return fmt.Errorf("restore wrapper: %w", use(ctx, conn))
	}

	called := false
	req.InspectRestored = func(_ context.Context, gotConn *pgx.Conn) error {
		called = true
		require.Same(t, conn, gotConn)
		return build.ErrRestoredNotInspected
	}
	_, err := Restored(ctx, req, restore, fixtureOpener)
	require.True(t, called)
	require.ErrorIs(t, err, build.ErrRestoredNotInspected)
	require.ErrorContains(t, err, "restored database was not inspected")

	req.InspectRestored = func(_ context.Context, _ *pgx.Conn) error {
		return errors.New("sensitive driver detail")
	}
	_, err = Restored(ctx, req, restore, fixtureOpener)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "sensitive driver detail")

	var mappingCount int
	passRestore := func(ctx context.Context, _ build.DatabaseRequest, suffix string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		if temporary {
			copyConn, _ := evaluationFixture(t)
			return use(ctx, copyConn)
		}
		require.Equal(t, "_eval", suffix)
		return use(ctx, conn)
	}
	req.InspectRestored = func(ctx context.Context, gotConn *pgx.Conn) error {
		require.Same(t, conn, gotConn)
		return gotConn.QueryRow(ctx, `SELECT count(*) FROM control_mapping`).Scan(&mappingCount)
	}
	result, err := Restored(ctx, req, passRestore, fixtureOpener)
	require.NoError(t, err)
	require.True(t, result.Restored)
	require.Equal(t, 3, mappingCount)
	require.Equal(t, "measured", result.RetrievalRecipeStatus)
	require.Len(t, result.Cases, len(req.Cases))
	require.Contains(t, result.CaseSets, "public")
	require.Contains(t, result.CaseSets, "licensed")
}

func TestRestored_RetrievalThree(t *testing.T) {
	ctx := t.Context()
	conn, req := evaluationFixture(t)
	req.RetrievalRecipe["version"] = 3
	require.Error(t, verifyRestored(ctx, conn, req))
	restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		db := conn
		if temporary {
			db, _ = evaluationFixture(t)
		}
		if _, err := db.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, req.RetrievalRecipe); err != nil {
			return err
		}
		return use(ctx, db)
	}
	result, err := Restored(ctx, req, restore, fixtureOpener)
	require.NoError(t, err)
	require.True(t, result.Restored)
	require.Equal(t, "measured", result.RetrievalRecipeStatus)
	require.Len(t, result.Cases, len(req.Cases))
	require.True(t, result.Invariant.Pass, "%+v", result.Invariant)
}

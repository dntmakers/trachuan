//go:build integration

package evaluate

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func typedLinksEvaluationFixture(t *testing.T) (*pgx.Conn, EvaluationRequest) {
	t.Helper()
	ctx := context.Background()
	conn, req := evaluationFixture(t)
	hash := strings.Repeat("a", 64)
	vector := make([]float32, 1024)
	vector[0] = 1
	encoded, err := json.Marshal(vector)
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(10,1,2,'B','B','control','Our second title','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(10,'Invented publisher title fw-alpha B','Invented body B','{}','{}');`)
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding) VALUES(10,1,10,0,'needle',$1,1,$2::vector)`, hash, string(encoded))
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding) VALUES(10,1,10,'public',$1,1,$2::vector)`, hash, string(encoded))
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `
 INSERT INTO body_posting(version_id,chunk_id,token,tf) VALUES(1,10,'needle',1);
 INSERT INTO public_posting(version_id,chunk_id,token,tf) VALUES(1,10,'public',1);
 UPDATE release SET control_count=5 WHERE singleton;
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 DELETE FROM control_mapping;
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
  VALUES(1,'within_version','fw-alpha','1','A','fw-alpha','1','B','moved-to','invented',1,1,true),
        (2,'cross_version','fw-alpha','2','A','fw-beta','1','A','related','invented',2,3,true),
        (3,'cross_version','fw-alpha','1','A','fw-beta','1','A','equivalent','invented',1,3,true),
        (4,'cross_version','fw-gamma','1','A','fw-beta','1','A','related','invented',4,3,true),
        (7,'cross_version','fw-alpha','2','A','fw-gamma','1','A','intersects','invented-shared',2,4,true);
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
  VALUES(5,'control_law','fw-alpha','1','A','vn','vn:vbpl:1','dieu-5','related','reviewed-knowledge',1,true),
        (6,'control_law','fw-gamma','1','A','vn','vn:vbpl:2','dieu-6','related','reviewed-knowledge',4,true);
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
  VALUES(2,'cross_version','Pre-existing licensed evidence','{2}',NULL),
        (4,'cross_version','Pre-existing gamma evidence','{4}',NULL),
        (5,'control_law','Verified law quote alpha.','{}',NULL),
        (6,'control_law','Verified law quote gamma.','{}',NULL),
        (7,'cross_version','Shared alpha-gamma evidence','{2,4}',NULL);
 INSERT INTO quality_gap(kind,class,version_id,subject,detail,blocks)
  VALUES('text_incomplete','text',4,'fw:fw-gamma:1','7',false);`)
	require.NoError(t, err)
	req.Controls = append(req.Controls, Control{Code: "fw-alpha", Version: "1", Citation: "B"})
	return conn, req
}

func TestTypedLinksProof_RestoredAndInvariantWithMixedCallers(t *testing.T) {
	ctx := context.Background()
	conn, req := typedLinksEvaluationFixture(t)
	var clones atomic.Int32
	restore := func(ctx context.Context, _ build.DatabaseRequest, suffix string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		if temporary {
			clones.Add(1)
			copyConn, _ := typedLinksEvaluationFixture(t)
			return use(ctx, copyConn)
		}
		require.Equal(t, "_eval", suffix)
		return use(ctx, conn)
	}
	var inspectedEdges int
	req.InspectRestored = func(ctx context.Context, gotConn *pgx.Conn) error {
		return gotConn.QueryRow(ctx, `SELECT count(*) FROM control_mapping`).Scan(&inspectedEdges)
	}

	result, err := Restored(ctx, req, restore, fixtureOpener)
	require.NoError(t, err)
	require.True(t, result.Restored)
	require.Equal(t, 7, inspectedEdges)
	require.True(t, result.Invariant.Pass, "invariant failed: %+v", result.Invariant.Callers)
	require.Equal(t, "evaluated", result.Invariant.MixedCoverage)
	require.EqualValues(t, 3, clones.Load())
	require.Len(t, result.Invariant.Callers, 3)
	require.Equal(t, []string{"free-only", "fw-alpha", "fw-gamma"}, []string{
		result.Invariant.Callers[0].Caller,
		result.Invariant.Callers[1].Caller,
		result.Invariant.Callers[2].Caller,
	})
	for _, caller := range result.Invariant.Callers {
		require.True(t, caller.Pass, "caller %s failed: %+v", caller.Caller, caller.Failures)
		require.Empty(t, caller.Failures)
		require.Equal(t, "pass", caller.Calibration)
		for _, class := range privateClasses() {
			got := caller.Classes[class]
			require.Equal(t, "evaluated", got.Status, "caller %s class %s", caller.Caller, class)
			require.True(t, got.Pass, "caller %s class %s", caller.Caller, class)
			require.True(t, got.PositiveControl, "caller %s class %s positive control", caller.Caller, class)
		}
	}

	key := []byte(strings.Repeat("k", 32))
	base, closeBase, err := fixtureOpener(ctx, conn, key)
	require.NoError(t, err)
	defer closeBase()

	callers := []struct {
		name               string
		caller             serve.Caller
		seesAlpha2Evidence bool
		seesGammaOwned     bool
		seesSharedEvidence bool
	}{
		{"free-only", freeCaller(), false, false, false},
		{"fw-alpha", serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == "fw-alpha" }}, true, false, false},
		{"fw-gamma", serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == "fw-gamma" }}, false, true, false},
		{"full", fullCaller(), true, true, true},
	}
	observedRaw := map[string]string{}
	for _, tc := range callers {
		observations, obsErr := observe(ctx, base, req, tc.caller)
		require.NoError(t, obsErr)
		var joined bytes.Buffer
		for _, o := range observations {
			joined.Write(o.Value)
		}
		raw := joined.String()
		observedRaw[tc.name] = raw
		require.Contains(t, raw, `"within_version"`)
		require.Contains(t, raw, `"cross_version"`)
		require.Contains(t, raw, `"control_law"`)
		require.Contains(t, raw, `"Verified law quote alpha."`)
		require.Contains(t, raw, `"Verified law quote gamma."`)
		require.Contains(t, raw, `"release":"20990101"`)
		if tc.seesAlpha2Evidence {
			require.Contains(t, raw, `"Pre-existing licensed evidence"`)
		} else {
			require.NotContains(t, raw, `"Pre-existing licensed evidence"`)
		}
		if tc.seesGammaOwned {
			require.Contains(t, raw, `"Pre-existing gamma evidence"`)
			require.Contains(t, raw, `"text_incomplete"`)
			require.Contains(t, raw, `"detail":"7"`)
		} else {
			require.NotContains(t, raw, `"Pre-existing gamma evidence"`)
			require.NotContains(t, raw, `"text_incomplete"`)
		}
		if tc.seesSharedEvidence {
			require.Contains(t, raw, `"Shared alpha-gamma evidence"`)
		} else {
			require.NotContains(t, raw, `"Shared alpha-gamma evidence"`)
		}
	}
	require.NotEqual(t, observedRaw["free-only"], observedRaw["fw-gamma"])

	twinConn, _ := typedLinksEvaluationFixture(t)
	_, err = twinConn.Exec(ctx, `UPDATE mapping_evidence SET evidence='Mutated shared alpha-gamma evidence' WHERE mapping_id=7`)
	require.NoError(t, err)
	twinEngine, closeTwin, err := fixtureOpener(ctx, twinConn, key)
	require.NoError(t, err)
	defer closeTwin()

	gammaCaller := serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == "fw-gamma" }}
	gammaTwinObs, err := observe(ctx, twinEngine, req, gammaCaller)
	require.NoError(t, err)
	var gammaTwinBuf bytes.Buffer
	for _, o := range gammaTwinObs {
		gammaTwinBuf.Write(o.Value)
	}
	require.Equal(t, observedRaw["fw-gamma"], gammaTwinBuf.String())
	require.NotContains(t, gammaTwinBuf.String(), `"Mutated shared alpha-gamma evidence"`)

	fullTwinObs, err := observe(ctx, twinEngine, req, fullCaller())
	require.NoError(t, err)
	var fullTwinBuf bytes.Buffer
	for _, o := range fullTwinObs {
		fullTwinBuf.Write(o.Value)
	}
	require.Contains(t, fullTwinBuf.String(), `"Mutated shared alpha-gamma evidence"`)
	require.NotEqual(t, observedRaw["full"], fullTwinBuf.String())
}

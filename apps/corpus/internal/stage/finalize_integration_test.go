//go:build integration

package stage

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
)

type testFinalizer struct {
	*controlStage
	result        Finalization
	err           error
	calls         int
	artifactsRoot string
}

func (s *testFinalizer) Finalize(ctx context.Context, env Env, tx pgx.Tx, run Run) (Finalization, error) {
	s.calls++
	s.artifactsRoot = env.Artifacts.Root
	_, err := tx.Exec(ctx, `UPDATE run SET message='finalized' WHERE id=$1`, run.ID)
	if err != nil {
		return Finalization{}, err
	}
	return s.result, s.err
}

var _ Finalizer = (*testFinalizer)(nil)

func TestFinalize_FencedAndIdempotent(t *testing.T) {
	env, in, base := controlSetup(t)
	env.Artifacts.Root = t.TempDir()
	st := &testFinalizer{controlStage: base}
	batchExec(t, env.DB, `INSERT INTO run_item (run_id,stage,item_key,state,batch) VALUES ($1,'fetch','done','done',0)`, in.RunID)
	stale := in
	stale.Generation--
	if _, err := CloseStage(context.Background(), env, st, stale, "extract"); !errors.Is(err, ErrSuperseded) || st.calls != 0 {
		t.Fatalf("stale err=%v calls=%d", err, st.calls)
	}
	first, err := CloseStage(context.Background(), env, st, in, "extract")
	if err != nil || first.NextStage != "extract" || st.artifactsRoot != env.Artifacts.Root {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := CloseStage(context.Background(), env, st, in, "extract")
	if err != nil || !reflect.DeepEqual(second, first) || st.calls != 1 {
		t.Fatalf("second=%+v calls=%d err=%v", second, st.calls, err)
	}
}

func TestFinalize_DomainFailureCommitsReason(t *testing.T) {
	env, in, base := controlSetup(t)
	st := &testFinalizer{controlStage: base, result: Finalization{Code: "scope_changed", Reason: "scope drift", ItemKey: "item", EvidenceRefs: []string{"evidence"}}}
	got, err := CloseStage(context.Background(), env, st, in, "extract")
	if err != nil || !got.Failed || got.Reason != "scope drift" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	again, err := CloseStage(context.Background(), env, st, in, "extract")
	if err != nil || !again.Failed || again.Reason != got.Reason || st.calls != 1 {
		t.Fatalf("again=%+v calls=%d err=%v", again, st.calls, err)
	}
	var state, next, message, reason string
	var count int
	err = env.DB.QueryRow(context.Background(), `SELECT state,next_stage,message,(SELECT count(*) FROM run_failure WHERE run_id=$1),(SELECT reason FROM run_failure WHERE run_id=$1) FROM run WHERE id=$1`, in.RunID).Scan(&state, &next, &message, &count, &reason)
	if err != nil || state != "failed" || next != "fetch" || message != "scope drift" || count != 1 || reason != message {
		t.Fatalf("state=%s next=%s message=%s count=%d reason=%s err=%v", state, next, message, count, reason, err)
	}
}

func TestFinalize_InfraErrorRollsBack(t *testing.T) {
	env, in, base := controlSetup(t)
	failure := errors.New("infrastructure")
	st := &testFinalizer{controlStage: base, err: failure}
	_, err := CloseStage(context.Background(), env, st, in, "extract")
	if !errors.Is(err, failure) {
		t.Fatalf("err=%v", err)
	}
	var message *string
	var next string
	if err = env.DB.QueryRow(context.Background(), `SELECT message,next_stage FROM run WHERE id=$1`, in.RunID).Scan(&message, &next); err != nil || message != nil || next != "fetch" {
		t.Fatalf("message=%v next=%s err=%v", message, next, err)
	}
}

func TestCloseStage_WithoutFinalizerUnchanged(t *testing.T) {
	env, in, st := controlSetup(t)
	got, err := CloseStage(context.Background(), env, st, in, "extract")
	if err != nil || got.Failed || got.NextStage != "extract" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCloseStage_CancellingSkipsFinalizer(t *testing.T) {
	for _, state := range []string{"cancelling", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			env, in, base := controlSetup(t)
			batchExec(t, env.DB, `UPDATE run SET state=$2 WHERE id=$1`, in.RunID, state)
			st := &testFinalizer{controlStage: base}
			got, err := CloseStage(context.Background(), env, st, in, "extract")
			if err != nil || !got.Cancelling || st.calls != 0 {
				t.Fatalf("result=%+v calls=%d err=%v", got, st.calls, err)
			}
			var gotState, next string
			var message *string
			err = env.DB.QueryRow(context.Background(), `SELECT state,next_stage,message FROM run WHERE id=$1`, in.RunID).Scan(&gotState, &next, &message)
			if err != nil || gotState != state || next != "fetch" || message != nil {
				t.Fatalf("state=%s next=%s message=%v err=%v", gotState, next, message, err)
			}
		})
	}
}

func TestFinalize_RecipeMismatchNeverCallsFinalizer(t *testing.T) {
	for _, snapshot := range []string{`{"Recipes":{}}`, `{"Recipes":{"fetch":"old"}}`} {
		t.Run(snapshot, func(t *testing.T) {
			env, in, base := controlSetup(t)
			batchExec(t, env.DB, `INSERT INTO run_item(run_id,stage,item_key,state,batch) VALUES ($1,'fetch','done','done',0),($1,'discover','vbpl:central','done',0)`, in.RunID)
			batchExec(t, env.DB, `INSERT INTO run_document(run_id,document_key,country,source,source_id,class,disposition) VALUES ($1,'vn:vbpl:1','vn','vbpl','1','primary','active')`, in.RunID)
			batchExec(t, env.DB, `INSERT INTO run_membership_evidence(run_id,document_key,stage,item_key,rule_kind,rule_value,response_sha256,artifact_hash,evidence_path,support_state) VALUES ($1,'vn:vbpl:1','discover','vbpl:central','term','law','response','artifact','path','retained')`, in.RunID)
			batchExec(t, env.DB, `INSERT INTO run_scope(run_id,seeds_snapshot,seeds_hash) VALUES ($1,'frozen','hash')`, in.RunID)
			batchExec(t, env.DB, `UPDATE run SET snapshot=$2::jsonb WHERE id=$1`, in.RunID, snapshot)
			const membershipState = `SELECT jsonb_build_array(to_jsonb(d),to_jsonb(e),to_jsonb(s))::text FROM run_document d JOIN run_membership_evidence e USING (run_id,document_key) JOIN run_scope s ON s.run_id=d.run_id WHERE d.run_id=$1`
			var before string
			if err := env.DB.QueryRow(context.Background(), membershipState, in.RunID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			st := &testFinalizer{controlStage: base}
			_, err := CloseStage(context.Background(), env, st, in, "extract")
			var next, disposition, supportState, frozen, hash string
			var message *string
			queryErr := env.DB.QueryRow(context.Background(), `SELECT next_stage,message,(SELECT disposition FROM run_document WHERE run_id=$1 AND document_key='vn:vbpl:1'),(SELECT support_state FROM run_membership_evidence WHERE run_id=$1),(SELECT convert_from(seeds_snapshot,'UTF8') FROM run_scope WHERE run_id=$1),(SELECT seeds_hash FROM run_scope WHERE run_id=$1) FROM run WHERE id=$1`, in.RunID).Scan(&next, &message, &disposition, &supportState, &frozen, &hash)
			var after string
			stateErr := env.DB.QueryRow(context.Background(), membershipState, in.RunID).Scan(&after)
			if err == nil || queryErr != nil || stateErr != nil || before != after || st.calls != 0 || next != "fetch" || message != nil || disposition != "active" || supportState != "retained" || frozen != "frozen" || hash != "hash" {
				t.Fatalf("calls=%d next=%s message=%v disposition=%s support=%s frozen=%s hash=%s err=%v query=%v state=%v changed=%t", st.calls, next, message, disposition, supportState, frozen, hash, err, queryErr, stateErr, before != after)
			}
		})
	}
}

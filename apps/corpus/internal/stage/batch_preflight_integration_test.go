//go:build integration

package stage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"github.com/jackc/pgx/v5"
)

type cachePreflightStage struct {
	*batchStage
	preflightErr   error
	preflightCalls int
	reuseCalls     int
	reuseErr       error
}

func (*cachePreflightStage) Name() string { return "build" }
func (s *cachePreflightStage) PreflightBuildCache(context.Context, Env, Run, Item) error {
	s.preflightCalls++
	return s.preflightErr
}
func (s *cachePreflightStage) VerifyReuse(context.Context, Env, Run, Item, artifact.Result) error {
	s.reuseCalls++
	return s.reuseErr
}
func (*cachePreflightStage) Rows(context.Context, Env, artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	return nil, nil
}
func (*cachePreflightStage) Resolve(context.Context, Env, Run, Item, artifact.Result) (Resolution, error) {
	return Resolution{}, nil
}

func TestRunBatch_BuildPreflightPrecedesCacheOpen(t *testing.T) {
	env, id, base := batchSetup(t)
	s := &cachePreflightStage{batchStage: base, preflightErr: errors.New("invalid capsule")}
	snap := Snapshot{GapPolicy: &GapPolicy{}, Recipes: map[string]string{"build": s.Recipe(Snapshot{})}}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	batchExec(t, env.DB, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, data)
	batchExec(t, env.DB, `UPDATE run_item SET stage='build',input_hash=$2 WHERE run_id=$1`, id, hash)
	if err = os.Symlink("build", filepath.Join(env.Artifacts.Root, "build")); err != nil {
		t.Fatal(err)
	}
	_, err = RunBatch(context.Background(), env, s, BatchInput{RunID: id, Generation: 2, Stage: "build"}, 1, BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
	if !errors.Is(err, s.preflightErr) || s.preflightCalls != 1 || s.reuseCalls != 0 || base.calls != 0 {
		t.Fatalf("err=%v preflight=%d reuse=%d process=%d", err, s.preflightCalls, s.reuseCalls, base.calls)
	}
}

func TestRunBatch_OptInBuildRequiresPreflight(t *testing.T) {
	env, id, s := batchSetup(t)
	snap := Snapshot{GapPolicy: &GapPolicy{}, Recipes: map[string]string{"build": s.Recipe(Snapshot{})}}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	batchExec(t, env.DB, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, data)
	batchExec(t, env.DB, `UPDATE run_item SET stage='build',input_hash=$2 WHERE run_id=$1`, id, strings.Repeat("a", 64))
	_, err = RunBatch(context.Background(), env, s, BatchInput{RunID: id, Generation: 2, Stage: "build"}, 1, BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
	if err == nil || s.calls != 0 {
		t.Fatalf("missing preflight: err=%v process=%d", err, s.calls)
	}
}

func TestRunBatch_LegacyBuildSkipsPreflightAndAdopts(t *testing.T) {
	env, id, base := batchSetup(t)
	s := &cachePreflightStage{batchStage: base, preflightErr: errors.New("unexpected preflight")}
	snap := Snapshot{Recipes: map[string]string{"build": s.Recipe(Snapshot{})}}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	_, err = env.Artifacts.Publish(context.Background(), "build", hash, s.Recipe(snap), func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "corpus.dump"), []byte("synthetic"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	batchExec(t, env.DB, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, data)
	batchExec(t, env.DB, `UPDATE run_item SET stage='build',input_hash=$2 WHERE run_id=$1`, id, hash)
	result, err := RunBatch(context.Background(), env, s, BatchInput{RunID: id, Generation: 2, Stage: "build"}, 1, BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
	if err != nil || result.Done != 1 || s.preflightCalls != 0 || s.reuseCalls != 1 || base.calls != 0 {
		t.Fatalf("result=%+v err=%v preflight=%d reuse=%d process=%d", result, err, s.preflightCalls, s.reuseCalls, base.calls)
	}
}

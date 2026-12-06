//go:build integration

package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/api/serviceerror"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

type predecessorTemporal struct{ client.Client }

func (predecessorTemporal) DescribeWorkflowExecution(context.Context, string, string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	return nil, serviceerror.NewNotFound("not running")
}

func (predecessorTemporal) ExecuteWorkflow(context.Context, client.StartWorkflowOptions, interface{}, ...interface{}) (client.WorkflowRun, error) {
	return nil, nil
}

func predecessorDeps(t *testing.T) Deps {
	t.Helper()
	db, err := pgxpool.New(context.Background(), testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return Deps{DB: db, Temporal: predecessorTemporal{}, Artifacts: artifact.Store{Root: realTempDir(t)}, NoClassificationSet: true, GapPolicy: optInPolicy(), Stages: []string{"discover"}, SourceList: json.RawMessage(`{"vbpl":{"selection_version":1}}`), RecipesFor: func(stage.Snapshot) map[string]string { return map[string]string{"discover": "one"} }, CheckDiskSpace: func(string, uint64) error { return nil }}
}

func predecessorSnapshot(t *testing.T, d Deps) (stage.Snapshot, int) {
	t.Helper()
	var raw []byte
	var generation int
	if err := d.DB.QueryRow(context.Background(), `SELECT snapshot,generation FROM run WHERE country='vn' AND rel='20990102_1'`).Scan(&raw, &generation); err != nil {
		t.Fatal(err)
	}
	var snap stage.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	return snap, generation
}

func predecessorReset(t *testing.T, d Deps) {
	t.Helper()
	if _, err := d.DB.Exec(context.Background(), `UPDATE run SET state='failed' WHERE country='vn' AND rel='20990102_1'`); err != nil {
		t.Fatal(err)
	}
}

func TestPreviousRelease_StartResume(t *testing.T) {
	ctx := context.Background()
	d := predecessorDeps(t)
	fx := writeSyntheticReleaseDir(t, true, 2)
	d.VerifyRelease = syntheticVerifier(fx.manifestMap, nil)
	d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
	if err := Start(ctx, d, "vn", "20990102_1", "", ""); err != nil {
		t.Fatal(err)
	}
	first, generation := predecessorSnapshot(t, d)
	if first.PredecessorProof == nil || first.PredecessorProof.State != "signed" {
		t.Fatalf("proof = %+v", first.PredecessorProof)
	}
	predecessorReset(t, d)
	if err := Start(ctx, d, "vn", "20990102_1", "", ""); err != nil {
		t.Fatal(err)
	}
	again, nextGeneration := predecessorSnapshot(t, d)
	if !reflect.DeepEqual(first.PredecessorProof, again.PredecessorProof) || nextGeneration != generation+1 {
		t.Fatalf("proof changed or generation did not advance")
	}
	predecessorReset(t, d)
	signedChoice := d.PreviousReport
	d.PreviousReport = ReportChoice{}
	if err := Start(ctx, d, "vn", "20990102_1", "", ""); err != nil {
		t.Fatal(err)
	}
	again, nextGeneration = predecessorSnapshot(t, d)
	if !reflect.DeepEqual(first.PredecessorProof, again.PredecessorProof) {
		t.Fatal("offline resume changed proof")
	}
	predecessorReset(t, d)
	d.PreviousReport = signedChoice
	if err := os.WriteFile(filepath.Join(fx.releaseDir, "manifest.sigstore.json"), []byte(`{"changed":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Start(ctx, d, "vn", "20990102_1", "", ""); err == nil {
		t.Fatal("changed bundle accepted")
	}
	after, afterGeneration := predecessorSnapshot(t, d)
	if !reflect.DeepEqual(again.PredecessorProof, after.PredecessorProof) || afterGeneration != nextGeneration {
		t.Fatal("failed resume changed committed proof or generation")
	}
}

func TestPreviousRelease_ConcurrentStart(t *testing.T) {
	d := predecessorDeps(t)
	fx := writeSyntheticReleaseDir(t, true, 2)
	d.VerifyRelease = syntheticVerifier(fx.manifestMap, nil)
	d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
	ready := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			results <- Start(context.Background(), d, "vn", "20990102_1", "", "")
		}()
	}
	close(ready)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("successful starts = %d, want 1", success)
	}
	snap, generation := predecessorSnapshot(t, d)
	if generation != 1 || snap.PredecessorProof == nil || snap.PredecessorProof.State != "signed" {
		t.Fatalf("generation=%d proof=%+v", generation, snap.PredecessorProof)
	}
}

func TestPreviousRelease_AbsenceAndRollback(t *testing.T) {
	for _, signed := range []bool{false, true} {
		t.Run(fmt.Sprint(signed), func(t *testing.T) {
			d := predecessorDeps(t)
			if signed {
				fx := writeSyntheticReleaseDir(t, false, 2)
				d.VerifyRelease = syntheticVerifier(fx.manifestMap, nil)
				d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
			} else {
				d.PreviousReport = ReportChoice{None: true}
			}
			if err := Start(context.Background(), d, "vn", "20990102_1", "", ""); err != nil {
				t.Fatal(err)
			}
			snap, generation := predecessorSnapshot(t, d)
			if snap.PredecessorProof == nil {
				t.Fatal("missing proof")
			}
			if signed {
				if snap.PredecessorProof.State != "signed" || snap.PredecessorProof.FindingsSHA256 != "none" || snap.PreviousReport.Path == "" {
					t.Fatalf("signed absence = %+v", snap.PredecessorProof)
				}
			} else if snap.PredecessorProof.State != "no_previous" || snap.PreviousReport.Path != "" {
				t.Fatalf("explicit none = %+v", snap.PredecessorProof)
			}
			predecessorReset(t, d)
			if signed {
				d.PreviousReport = ReportChoice{None: true}
			} else {
				fx := writeSyntheticReleaseDir(t, false, 2)
				d.VerifyRelease = syntheticVerifier(fx.manifestMap, nil)
				d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
			}
			if err := Start(context.Background(), d, "vn", "20990102_1", "", ""); err == nil {
				t.Fatal("accepted replacement decision")
			}
			after, next := predecessorSnapshot(t, d)
			if next != generation || !reflect.DeepEqual(snap.PredecessorProof, after.PredecessorProof) {
				t.Fatal("replacement changed committed decision")
			}
		})
	}
	t.Run("post-freeze failure rolls back run", func(t *testing.T) {
		d := predecessorDeps(t)
		fx := writeSyntheticReleaseDir(t, true, 2)
		d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
		d.VerifyRelease = syntheticVerifier(fx.manifestMap, nil)
		d.RecipesFor = func(stage.Snapshot) map[string]string { return nil }
		if err := Start(context.Background(), d, "vn", "20990102_1", "", ""); err == nil || !strings.Contains(err.Error(), "missing recipe") {
			t.Fatalf("error = %v", err)
		}
		var count int
		if err := d.DB.QueryRow(context.Background(), `SELECT count(*) FROM run`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("run count=%d err=%v", count, err)
		}
	})
	t.Run("verification failure leaves no run", func(t *testing.T) {
		d := predecessorDeps(t)
		fx := writeSyntheticReleaseDir(t, true, 2)
		d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
		d.VerifyRelease = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			return nil, errors.New("invalid signature")
		}
		if err := Start(context.Background(), d, "vn", "20990102_1", "", ""); err == nil {
			t.Fatal("accepted invalid signature")
		}
		var count int
		if err := d.DB.QueryRow(context.Background(), `SELECT count(*) FROM run`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("run count=%d err=%v", count, err)
		}
	})
}

func TestPreviousRelease_FailuresPreserveDecision(t *testing.T) {
	for _, mode := range []string{"missing", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			d := predecessorDeps(t)
			fx := writeSyntheticReleaseDir(t, true, 2)
			d.VerifyRelease = syntheticVerifier(fx.manifestMap, nil)
			d.PreviousReport = ReportChoice{Path: fx.reportPath, ReleaseDir: fx.releaseDir}
			if err := Start(context.Background(), d, "vn", "20990102_1", "", ""); err != nil {
				t.Fatal(err)
			}
			before, generation := predecessorSnapshot(t, d)
			predecessorReset(t, d)
			member := filepath.Join(d.Artifacts.Abs(before.PreviousReport.Path), "manifest.sigstore.json")
			var err error
			if mode == "missing" {
				err = os.Remove(member)
			} else {
				err = os.WriteFile(member, []byte("bad"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			d.PreviousReport = ReportChoice{}
			d.VerifyRelease = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
				return nil, errors.New("unexpected verification")
			}
			if err = Start(context.Background(), d, "vn", "20990102_1", "", ""); err == nil {
				t.Fatal("accepted broken capsule")
			}
			contents, readErr := os.ReadFile(member)
			if mode == "missing" && !errors.Is(readErr, os.ErrNotExist) || mode == "malformed" && (readErr != nil || string(contents) != "bad") {
				t.Fatalf("capsule was replaced: contents=%q err=%v", contents, readErr)
			}
			after, next := predecessorSnapshot(t, d)
			if next != generation || !reflect.DeepEqual(before.PredecessorProof, after.PredecessorProof) {
				t.Fatal("failed resume changed proof or generation")
			}
		})
	}
}

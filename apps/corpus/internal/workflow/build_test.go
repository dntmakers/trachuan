package workflow

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"

	"danny.vn/trachuan/apps/corpus/internal/run"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	temporalworkflow "go.temporal.io/sdk/workflow"
)

func workflowTest(t *testing.T) *testsuite.TestWorkflowEnvironment {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(BuildRelease)
	a := &Activities{}
	env.RegisterActivity(a)
	env.RegisterActivityWithOptions(func(context.Context, stage.BatchInput) (stage.BatchResult, error) { return stage.BatchResult{}, nil }, activity.RegisterOptions{Name: "fetch"})
	return env
}

func testInput() run.BuildInput {
	return run.BuildInput{RunID: 1, Generation: 1, Stage: "fetch", HistoryLimit: 5000}
}
func markMock(env *testsuite.TestWorkflowEnvironment, to string) *testsuite.MockCallWrapper {
	return markMockResult(env, to, true)
}
func markMockResult(env *testsuite.TestWorkflowEnvironment, to string, result bool) *testsuite.MockCallWrapper {
	return env.OnActivity("MarkRun", mock.Anything, mock.MatchedBy(func(in stage.MarkInput) bool { return in.To == to })).Return(result, nil).Once()
}
func planMock(env *testsuite.TestWorkflowEnvironment, result stage.PlanResult) {
	env.OnActivity("PlanStage", mock.Anything, mock.Anything).Return(result, nil).Once()
}
func finishMock(env *testsuite.TestWorkflowEnvironment, result stage.CloseResult) {
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Return(result, nil).Once()
	env.OnActivity("Checkpoint", mock.Anything, mock.Anything).Return("", nil).Once()
}
func TestBuildRelease_BeginMarksRunning(t *testing.T) {
	env := workflowTest(t)
	in := testInput()
	in.Begin = true
	markMock(env, "running")
	planMock(env, stage.PlanResult{Cancelling: true})
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_ContinuesAsNewWithNextStage(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	finishMock(env, stage.CloseResult{NextStage: "extract"})
	env.ExecuteWorkflow(BuildRelease, testInput())
	if !env.IsWorkflowCompleted() || !temporalworkflow.IsContinueAsNewError(env.GetWorkflowError()) {
		t.Fatalf("error: %v", env.GetWorkflowError())
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_StopsAtUntilAndMarksPaused(t *testing.T) {
	env := workflowTest(t)
	in := testInput()
	in.Until = in.Stage
	planMock(env, stage.PlanResult{})
	finishMock(env, stage.CloseResult{NextStage: "extract"})
	markMock(env, "paused")
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_DrainsBatchesThenCancels(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{Batches: []int{0, 1}})
	env.OnActivity("fetch", mock.Anything, mock.Anything).Return(stage.BatchResult{Cancelling: true}, nil).Once()
	env.OnActivity("fetch", mock.Anything, mock.Anything).Return(stage.BatchResult{}, nil).Once()
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_CancelledBeforePlanning(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{Cancelling: true})
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_FailedItemsFailRun(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Return(stage.CloseResult{Failed: true, Counts: stage.Counts{Failed: 2}}, nil).Once()
	markMock(env, "failed")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_SupersededEndsQuietly(t *testing.T) {
	env := workflowTest(t)
	env.OnActivity("PlanStage", mock.Anything, mock.Anything).Return(stage.PlanResult{}, temporal.NewNonRetryableApplicationError("superseded", "superseded", nil)).Once()
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_FailsAboveHistoryLimit(t *testing.T) {
	env := workflowTest(t)
	in := testInput()
	in.HistoryLimit = 10
	env.SetCurrentHistoryLength(11)
	markMock(env, "failed")
	env.ExecuteWorkflow(BuildRelease, in)
	if env.GetWorkflowError() == nil {
		t.Fatal("expected history limit error")
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_RunsOnlyListedBatches(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{Batches: []int{0, 2}})
	for _, n := range []int{0, 2} {
		env.OnActivity("fetch", mock.Anything, mock.MatchedBy(func(in stage.BatchInput) bool { return in.Batch == n })).Return(stage.BatchResult{}, nil).Once()
	}
	finishMock(env, stage.CloseResult{})
	markMock(env, "paused")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}
func TestBuildRelease_ActivityErrorMarksRunFailed(t *testing.T) {
	env := workflowTest(t)
	env.OnActivity("PlanStage", mock.Anything, mock.Anything).Return(stage.PlanResult{}, temporal.NewNonRetryableApplicationError("broken", "broken", nil)).Once()
	markMock(env, "failed")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if env.GetWorkflowError() == nil {
		t.Fatal("expected the activity error")
	}
	env.AssertExpectations(t)
}

func TestBuildRelease_EightBatchesStartBeforeAnyFinishes(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{Batches: []int{0, 1, 2, 3, 4, 5, 6, 7}})
	var started atomic.Int32
	gate := make(chan struct{})
	env.OnActivity("fetch", mock.Anything, mock.Anything).Return(func(ctx context.Context, _ stage.BatchInput) (stage.BatchResult, error) {
		if started.Add(1) == 8 {
			close(gate)
		}
		select {
		case <-gate:
			return stage.BatchResult{}, nil
		case <-testwait.Context(t, context.Background()).Done():
			return stage.BatchResult{}, context.DeadlineExceeded
		}
	}).Times(8)
	finishMock(env, stage.CloseResult{})
	markMock(env, "paused")
	in := testInput()
	in.BatchesInFlight = 8
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	if started.Load() != 8 {
		t.Fatalf("started %d batches", started.Load())
	}
}

func TestBuildRelease_RefusedPauseFinishesCancel(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	finishMock(env, stage.CloseResult{})
	markMockResult(env, "paused", false)
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}

func TestBuildRelease_RefusedBeginStops(t *testing.T) {
	env := workflowTest(t)
	in := testInput()
	in.Begin = true
	markMockResult(env, "running", false)
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}

func TestBuildRelease_RefusedFailureFinishesCancel(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Return(stage.CloseResult{Failed: true, Counts: stage.Counts{Failed: 1}}, nil).Once()
	markMockResult(env, "failed", false)
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}

func TestBuildRelease_HeartbeatTimeout(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input time.Duration
		want  time.Duration
	}{{"older history", 0, 2 * time.Minute}, {"configured", 2 * time.Second, 2 * time.Second}} {
		t.Run(tc.name, func(t *testing.T) {
			env := workflowTest(t)
			planMock(env, stage.PlanResult{Batches: []int{0}})
			var got time.Duration
			env.OnActivity("fetch", mock.Anything, mock.Anything).Return(func(ctx context.Context, _ stage.BatchInput) (stage.BatchResult, error) {
				got = activity.GetInfo(ctx).HeartbeatTimeout
				return stage.BatchResult{}, nil
			}).Once()
			finishMock(env, stage.CloseResult{})
			markMock(env, "paused")
			in := testInput()
			in.HeartbeatTimeout = tc.input
			env.ExecuteWorkflow(BuildRelease, in)
			if err := env.GetWorkflowError(); err != nil || got != tc.want {
				t.Fatalf("heartbeat timeout = %v, want %v; error = %v", got, tc.want, err)
			}
		})
	}
}

func TestBuildRelease_CloseResultDecidesEvaluated(t *testing.T) {
	for _, tc := range []struct {
		name, stage, until string
		closed             stage.CloseResult
		want               string
	}{
		{"older run ends at eval", "eval", "", stage.CloseResult{Evaluated: true}, "evaluated"},
		{"older run until eval", "eval", "eval", stage.CloseResult{Evaluated: true}, "evaluated"},
		{"decided run pauses until eval", "eval", "eval", stage.CloseResult{NextStage: "evidence"}, "paused"},
		{"decided run ends at evidence", "evidence", "", stage.CloseResult{Evaluated: true}, "evaluated"},
		{"last stage not evaluated", "fetch", "", stage.CloseResult{}, "paused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := workflowTest(t)
			in := testInput()
			in.Stage, in.Until = tc.stage, tc.until
			planMock(env, stage.PlanResult{})
			finishMock(env, tc.closed)
			markMock(env, tc.want)
			env.ExecuteWorkflow(BuildRelease, in)
			if err := env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			env.AssertExpectations(t)
		})
	}
}

func TestBuildRelease_ReadsCloseVersionBeforeCloseStage(t *testing.T) {
	env := workflowTest(t)
	var mu sync.Mutex
	var order []string
	record := func(step string) func(mock.Arguments) {
		return func(mock.Arguments) {
			mu.Lock()
			defer mu.Unlock()
			order = append(order, step)
		}
	}
	env.OnGetVersion("close-evaluated", temporalworkflow.DefaultVersion, temporalworkflow.Version(1)).Run(record("version")).Return(temporalworkflow.Version(1))
	in := testInput()
	in.Stage = "evidence"
	planMock(env, stage.PlanResult{})
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Run(record("close")).Return(stage.CloseResult{Evaluated: true}, nil).Once()
	env.OnActivity("Checkpoint", mock.Anything, mock.Anything).Return("", nil).Once()
	markMock(env, "evaluated")
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
	if !reflect.DeepEqual(order, []string{"version", "close"}) {
		t.Fatalf("order = %v", order)
	}
}

func TestBuildRelease_DefaultVersionKeepsEvalComplete(t *testing.T) {
	for _, tc := range []struct {
		name         string
		evalComplete temporalworkflow.Version
		want         string
	}{
		{"recorded eval-complete", 1, "evaluated"},
		{"before eval-complete", temporalworkflow.DefaultVersion, "paused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := workflowTest(t)
			env.OnGetVersion("close-evaluated", temporalworkflow.DefaultVersion, temporalworkflow.Version(1)).Return(temporalworkflow.DefaultVersion)
			env.OnGetVersion("eval-complete", temporalworkflow.DefaultVersion, temporalworkflow.Version(1)).Return(tc.evalComplete)
			in := testInput()
			in.Stage = "eval"
			planMock(env, stage.PlanResult{})
			finishMock(env, stage.CloseResult{})
			markMock(env, tc.want)
			env.ExecuteWorkflow(BuildRelease, in)
			if err := env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			env.AssertExpectations(t)
		})
	}
}

type dispatchInterceptor struct {
	interceptor.WorkerInterceptorBase
	stage string
	count *atomic.Int32
}

func (i *dispatchInterceptor) InterceptWorkflow(_ temporalworkflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	return &dispatchInbound{WorkflowInboundInterceptorBase: interceptor.WorkflowInboundInterceptorBase{Next: next}, stage: i.stage, count: i.count}
}

type dispatchInbound struct {
	interceptor.WorkflowInboundInterceptorBase
	stage string
	count *atomic.Int32
}

func (i *dispatchInbound) Init(next interceptor.WorkflowOutboundInterceptor) error {
	return i.Next.Init(&dispatchOutbound{WorkflowOutboundInterceptorBase: interceptor.WorkflowOutboundInterceptorBase{Next: next}, stage: i.stage, count: i.count})
}

type dispatchOutbound struct {
	interceptor.WorkflowOutboundInterceptorBase
	stage string
	count *atomic.Int32
}

func (i *dispatchOutbound) ExecuteActivity(ctx temporalworkflow.Context, name string, args ...any) temporalworkflow.Future {
	if name == i.stage {
		i.count.Add(1)
	}
	return i.Next.ExecuteActivity(ctx, name, args...)
}

func observeBatchDispatch(t *testing.T, env *testsuite.TestWorkflowEnvironment, stage string, target int32) {
	t.Helper()
	var dispatched atomic.Int32
	var checked atomic.Bool
	env.SetWorkerOptions(worker.Options{Interceptors: []interceptor.WorkerInterceptor{&dispatchInterceptor{stage: stage, count: &dispatched}}})
	env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
		if info.ActivityType.Name == stage && checked.CompareAndSwap(false, true) {
			if got := dispatched.Load(); got != target {
				t.Errorf("dispatched %d batches while first wave was held, want %d", got, target)
			}
		}
	})
}

func batchBarrier(t *testing.T, target int32) (func(context.Context) error, func()) {
	t.Helper()
	guard, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	ready, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	var entered atomic.Int32
	return func(ctx context.Context) error {
			if entered.Add(1) == target {
				close(ready)
			}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			case <-guard.Done():
				return guard.Err()
			}
		}, func() {
			defer close(done)
			defer close(release)
			select {
			case <-ready:
			case <-guard.Done():
				if !errors.Is(guard.Err(), context.Canceled) {
					t.Error("first batch wave did not start")
				}
			}
		}
}

func TestBuildRelease_EmbedLimitsBatches(t *testing.T) {
	env := workflowTest(t)
	env.RegisterActivityWithOptions(func(context.Context, stage.BatchInput) (stage.BatchResult, error) { return stage.BatchResult{}, nil }, activity.RegisterOptions{Name: "embed"})
	planMock(env, stage.PlanResult{Batches: []int{0, 1, 2, 3}})
	observeBatchDispatch(t, env, "embed", 2)
	barrier, checkWave := batchBarrier(t, 2)
	go checkWave()
	var active, maximum atomic.Int32
	env.OnActivity("embed", mock.Anything, mock.Anything).Return(func(ctx context.Context, _ stage.BatchInput) (stage.BatchResult, error) {
		n := active.Add(1)
		for old := maximum.Load(); n > old && !maximum.CompareAndSwap(old, n); old = maximum.Load() {
		}
		err := barrier(ctx)
		active.Add(-1)
		return stage.BatchResult{}, err
	}).Times(4)
	finishMock(env, stage.CloseResult{})
	markMock(env, "paused")
	in := testInput()
	in.Stage = "embed"
	in.BatchesInFlight = 8
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	if got := maximum.Load(); got != 2 {
		t.Fatalf("maximum active = %d, want 2", got)
	}
}

func TestBuildRelease_FetchLimitsBatches(t *testing.T) {
	env := workflowTest(t)
	batches := make([]int, 20)
	for i := range batches {
		batches[i] = i
	}
	planMock(env, stage.PlanResult{Batches: batches})
	observeBatchDispatch(t, env, "fetch", 16)
	barrier, checkWave := batchBarrier(t, 16)
	go checkWave()
	var active, maximum atomic.Int32
	env.OnActivity("fetch", mock.Anything, mock.Anything).Return(func(ctx context.Context, _ stage.BatchInput) (stage.BatchResult, error) {
		n := active.Add(1)
		for old := maximum.Load(); n > old && !maximum.CompareAndSwap(old, n); old = maximum.Load() {
		}
		err := barrier(ctx)
		active.Add(-1)
		return stage.BatchResult{}, err
	}).Times(20)
	finishMock(env, stage.CloseResult{})
	markMock(env, "paused")
	in := testInput()
	in.BatchesInFlight = 8
	in.FetchBatchesInFlight = 16
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	if n := maximum.Load(); n != 16 {
		t.Fatalf("maximum active = %d, want 16", n)
	}
}

func TestBuildRelease_OtherStageKeepsBatchLimit(t *testing.T) {
	env := workflowTest(t)
	env.RegisterActivityWithOptions(func(context.Context, stage.BatchInput) (stage.BatchResult, error) { return stage.BatchResult{}, nil }, activity.RegisterOptions{Name: "extract"})
	batches := make([]int, 12)
	for i := range batches {
		batches[i] = i
	}
	planMock(env, stage.PlanResult{Batches: batches})
	observeBatchDispatch(t, env, "extract", 8)
	barrier, checkWave := batchBarrier(t, 8)
	go checkWave()
	var active, maximum atomic.Int32
	env.OnActivity("extract", mock.Anything, mock.Anything).Return(func(ctx context.Context, _ stage.BatchInput) (stage.BatchResult, error) {
		n := active.Add(1)
		for old := maximum.Load(); n > old && !maximum.CompareAndSwap(old, n); old = maximum.Load() {
		}
		err := barrier(ctx)
		active.Add(-1)
		return stage.BatchResult{}, err
	}).Times(12)
	finishMock(env, stage.CloseResult{})
	markMock(env, "paused")
	in := testInput()
	in.Stage = "extract"
	in.BatchesInFlight = 8
	in.FetchBatchesInFlight = 16
	env.ExecuteWorkflow(BuildRelease, in)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	if n := maximum.Load(); n != 8 {
		t.Fatalf("maximum active = %d, want 8", n)
	}
}

func TestBuildRelease_CloseCancelling(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Return(stage.CloseResult{Cancelling: true}, nil).Once()
	markMock(env, "cancelled")
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}

func TestBuildRelease_FinalizationFailureReason(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Return(stage.CloseResult{Failed: true, Reason: "scope drift"}, nil).Once()
	env.OnActivity("MarkRun", mock.Anything, mock.MatchedBy(func(in stage.MarkInput) bool { return in.To == "failed" && in.Message == "scope drift" })).Return(true, nil).Once()
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	env.AssertExpectations(t)
}

func TestBuildRelease_PausedSourceEndsFailed(t *testing.T) {
	env := workflowTest(t)
	planMock(env, stage.PlanResult{})
	var state atomic.Value
	state.Store("running")
	const reason = "source_paused: vbpl"
	env.OnActivity("CloseStage", mock.Anything, mock.Anything).Return(func(context.Context, stage.StageInput) (stage.CloseResult, error) {
		state.Store("failed")
		return stage.CloseResult{Failed: true, Reason: reason}, nil
	}).Once()
	env.OnActivity("MarkRun", mock.Anything, mock.Anything).Return(func(_ context.Context, in stage.MarkInput) (bool, error) {
		if len(in.From) != 1 || in.From[0] != state.Load().(string) || in.To != "failed" || in.Message != reason {
			return false, nil
		}
		state.Store(in.To)
		return true, nil
	}).Once()
	env.ExecuteWorkflow(BuildRelease, testInput())
	if err := env.GetWorkflowError(); err != nil || state.Load() != "failed" {
		t.Fatalf("state=%v err=%v", state.Load(), err)
	}
	env.AssertExpectations(t)
}

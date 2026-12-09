//go:build integration

package testtemporal

import (
	"context"
	"fmt"
	"os"
	"testing"

	"danny.vn/trachuan/internal/testwait"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

func TestMain(m *testing.M) {
	code := m.Run()
	if err := Stop(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "stop Temporal server:", err)
		code = 1
	}
	os.Exit(code)
}

func TestServer_ContinuedRunStartsWithoutBackoff(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	temporal := Server(t).Client()
	queue := "continue-" + Release()
	w := worker.New(temporal, queue, worker.Options{})
	w.RegisterWorkflowWithOptions(func(ctx workflow.Context, again bool) error {
		if again {
			return workflow.NewContinueAsNewError(ctx, "continue", false)
		}
		return nil
	}, workflow.RegisterOptions{Name: "continue"})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	run, err := temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: queue, TaskQueue: queue}, "continue", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = run.Get(ctx, nil); err != nil {
		t.Fatal(err)
	}
	event, err := temporal.GetWorkflowHistory(ctx, queue, "", false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT).Next()
	if err != nil {
		t.Fatal(err)
	}
	started := event.GetWorkflowExecutionStartedEventAttributes()
	if started.GetContinuedExecutionRunId() == "" {
		t.Fatalf("latest run did not continue a previous run: %v", event)
	}
	if backoff := started.GetFirstWorkflowTaskBackoff().AsDuration(); backoff != 0 {
		t.Fatalf("continued run first workflow task backoff = %s, want 0", backoff)
	}
}

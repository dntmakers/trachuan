package classify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

type failingCountWire struct {
	mu                       sync.Mutex
	calls, active, cancelled int
	entered                  chan struct{}
	fail                     chan struct{}
}

func (w *failingCountWire) RoundTrip(req *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.calls++
	first := w.calls == 1
	w.active++
	w.mu.Unlock()
	defer func() { w.mu.Lock(); w.active--; w.mu.Unlock() }()
	w.entered <- struct{}{}
	if first {
		select {
		case <-w.fail:
			return nil, fmt.Errorf("count failed")
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	<-req.Context().Done()
	w.mu.Lock()
	w.cancelled++
	w.mu.Unlock()
	return nil, req.Context().Err()
}

type observedContext struct {
	context.Context
	waiting chan struct{}
}

func (c observedContext) Done() <-chan struct{} {
	close(c.waiting)
	return c.Context.Done()
}

type parallelCountWire struct {
	mu              sync.Mutex
	active, maximum int
	entered         chan struct{}
	release         chan struct{}
}

func (w *parallelCountWire) RoundTrip(req *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.active++
	if w.active > w.maximum {
		w.maximum = w.active
	}
	w.mu.Unlock()
	defer func() { w.mu.Lock(); w.active--; w.mu.Unlock() }()
	w.entered <- struct{}{}
	select {
	case <-w.release:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	raw := `{"object":"response.input_tokens","input_tokens":100}`
	return &http.Response{StatusCode: 200, ContentLength: int64(len(raw)), Body: io.NopCloser(strings.NewReader(raw)), Header: http.Header{}}, nil
}

func TestParallelTrialCounts_BoundAndFailure(t *testing.T) {
	ctx := testwait.Context(t, t.Context())
	started := make(chan int, openAITrialCountConcurrency*2)
	release := make(chan struct{})
	var mu sync.Mutex
	active, maximum := 0, 0
	done := make(chan error, 1)
	go func() {
		done <- parallelTrialCounts(ctx, openAITrialCountConcurrency*2, func(ctx context.Context, i int) error {
			mu.Lock()
			active++
			maximum = max(maximum, active)
			mu.Unlock()
			defer func() { mu.Lock(); active--; mu.Unlock() }()
			started <- i
			select {
			case <-release:
				return fmt.Errorf("count failed")
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	for range openAITrialCountConcurrency {
		select {
		case <-started:
		case <-ctx.Done():
			close(release)
			if err := <-done; err != nil {
				t.Errorf("worker returned: %v", err)
			}
			t.Fatal("workers did not start")
		}
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("failed count was accepted")
	}
	if maximum != openAITrialCountConcurrency || active != 0 {
		t.Fatalf("maximum=%d active=%d", maximum, active)
	}
}

func TestOpenAITrialCount_ConcurrentCacheHit(t *testing.T) {
	o, _, _, _, _ := trialFixture(t)
	if err := durableDirectory(o.Out); err != nil {
		t.Fatal(err)
	}
	w := &parallelCountWire{entered: make(chan struct{}, 2), release: make(chan struct{})}
	trial := &openAITrial{o: o, client: NewOpenAITrialClient("fixture-credential", "fixture_project", w), counts: map[string]int64{}, state: openAITrialState{Phase: trialPreparing}}
	ctx := testwait.Context(t, t.Context())
	done := make(chan error, 2)
	for range 2 {
		go func() {
			n, err := trial.count(ctx, []byte("same request"), []byte("{}"))
			if err == nil && n != 100 {
				err = fmt.Errorf("unexpected count %d", n)
			}
			done <- err
		}()
	}
	select {
	case <-w.entered:
	case <-ctx.Done():
		close(w.release)
		for range 2 {
			if err := <-done; err != nil {
				t.Errorf("count returned: %v", err)
			}
		}
		t.Fatal("count did not start")
	}
	close(w.release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if len(w.entered) != 0 {
		t.Fatal("duplicate count call")
	}
	entries, err := os.ReadDir(o.Out)
	if err != nil {
		t.Fatal(err)
	}
	dispatches, results := 0, 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".dispatch.json") {
			dispatches++
		}
		if strings.HasSuffix(entry.Name(), ".result.json") {
			results++
		}
	}
	if dispatches != 1 || results != 1 {
		t.Fatalf("dispatches=%d results=%d", dispatches, results)
	}
}

func TestOpenAITrialCount_WaiterCancellationAndLeaderFailure(t *testing.T) {
	o, _, _, _, _ := trialFixture(t)
	if err := durableDirectory(o.Out); err != nil {
		t.Fatal(err)
	}
	wire := &failingCountWire{entered: make(chan struct{}, 1), fail: make(chan struct{})}
	trial := &openAITrial{o: o, client: NewOpenAITrialClient("fixture-credential", "fixture_project", wire), counts: map[string]int64{}, state: openAITrialState{Phase: trialPreparing}}
	ctx := testwait.Context(t, t.Context())
	leader := make(chan error, 1)
	go func() { _, err := trial.count(ctx, []byte("same"), []byte("{}")); leader <- err }()
	select {
	case <-wire.entered:
	case <-ctx.Done():
		t.Fatal("leader did not start")
	}
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cancelWaiting, failureWaiting := make(chan struct{}), make(chan struct{})
	cancelled, failed := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := trial.count(observedContext{waitCtx, cancelWaiting}, []byte("same"), []byte("{}"))
		cancelled <- err
	}()
	go func() {
		_, err := trial.count(observedContext{ctx, failureWaiting}, []byte("same"), []byte("{}"))
		failed <- err
	}()
	for _, ready := range []chan struct{}{cancelWaiting, failureWaiting} {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("waiter did not start")
		}
	}
	cancel()
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter cancellation: %v", err)
	}
	close(wire.fail)
	leaderErr, waiterErr := <-leader, <-failed
	if leaderErr == nil || waiterErr == nil || leaderErr.Error() != waiterErr.Error() {
		t.Fatalf("leader error=%v waiter error=%v", leaderErr, waiterErr)
	}
	if wire.calls != 1 || wire.active != 0 {
		t.Fatalf("calls=%d active=%d", wire.calls, wire.active)
	}
}

func TestOpenAITrialArticles_ParallelGroupsKeepOrder(t *testing.T) {
	o, docs, _, nodes, _ := trialFixture(t)
	var err error
	o.Recipe, err = NewArticleRecipe(o.Recipe, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	w := &parallelCountWire{entered: make(chan struct{}, 2), release: make(chan struct{})}
	trial := &openAITrial{o: o, client: NewOpenAITrialClient("fixture-credential", "fixture_project", w), counts: map[string]int64{}, state: openAITrialState{Phase: trialPreparing}, result: Submission{Results: map[string]Outcome{}}}
	if err := durableDirectory(o.Out); err != nil {
		t.Fatal(err)
	}
	articles := []Article{{DocumentKey: docs[0].Key, Anchor: "a1", Chapter: "one", Text: "one"}, {DocumentKey: docs[0].Key, Anchor: "a2", Chapter: "two", Text: "two"}}
	families := FamilyArtifact{Documents: map[string]Outcome{docs[0].Key: {Outcome: "ok", Codes: []string{"F"}}}}
	ctx := testwait.Context(t, t.Context())
	done := make(chan error, 1)
	go func() { done <- trial.planArticles(ctx, articles, families, nodes) }()
	for range articles {
		select {
		case <-w.entered:
		case <-ctx.Done():
			close(w.release)
			if err := <-done; err != nil {
				t.Errorf("worker returned: %v", err)
			}
			t.Fatal("article groups did not count concurrently")
		}
	}
	close(w.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(trial.result.Items) != 2 || trial.result.Items[0].Article.Articles[0].Anchor != "a1" || trial.result.Items[1].Article.Articles[0].Anchor != "a2" {
		t.Fatalf("article order changed: %+v", trial.result.Items)
	}
}

func TestOpenAITrialDocuments_CountFailureDrainsCalls(t *testing.T) {
	o, docs, menu, _, _ := trialFixture(t)
	o.DryRun = true
	docs = append(docs, Document{Key: "vn/doc2", Title: "Second"})
	w := &failingCountWire{entered: make(chan struct{}, len(docs)), fail: make(chan struct{})}
	ctx := testwait.Context(t, t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := RunOpenAIDocumentTrial(ctx, o, NewOpenAITrialClient("fixture-credential", "fixture_project", w), docs, menu)
		done <- err
	}()
	for range docs {
		select {
		case <-w.entered:
		case <-ctx.Done():
			close(w.fail)
			if err := <-done; err != nil {
				t.Errorf("worker returned: %v", err)
			}
			t.Fatal("counts did not start")
		}
	}
	close(w.fail)
	if err := <-done; err == nil {
		t.Fatal("failed count was accepted")
	}
	if w.active != 0 || w.cancelled != len(docs)-1 {
		t.Fatalf("active=%d cancelled=%d", w.active, w.cancelled)
	}
	trialAbsent(t, o.Out, "input.jsonl")
}

func TestOpenAITrialDocuments_ParallelCounts(t *testing.T) {
	o, docs, menu, _, _ := trialFixture(t)
	o.DryRun = true
	docs = append(docs, Document{Key: "vn/doc2", Title: "Second"})
	w := &parallelCountWire{entered: make(chan struct{}, len(docs)), release: make(chan struct{})}
	ctx := testwait.Context(t, t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := RunOpenAIDocumentTrial(ctx, o, NewOpenAITrialClient("fixture-credential", "fixture_project", w), docs, menu)
		done <- err
	}()
	for range docs {
		select {
		case <-w.entered:
		case <-ctx.Done():
			close(w.release)
			if err := <-done; err != nil {
				t.Errorf("worker returned: %v", err)
			}
			t.Fatal("counts did not run concurrently")
		}
	}
	close(w.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if w.maximum != 2 || w.active != 0 {
		t.Fatalf("maximum=%d active=%d", w.maximum, w.active)
	}
}

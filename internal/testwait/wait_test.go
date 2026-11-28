package testwait

import (
	"context"
	"testing"
	"time"
)

type fakeTest struct {
	deadline    time.Time
	hasDeadline bool
	cleanup     func()
}

func (*fakeTest) Helper()                       {}
func (f *fakeTest) Deadline() (time.Time, bool) { return f.deadline, f.hasDeadline }
func (f *fakeTest) Cleanup(fn func())           { f.cleanup = fn }

func TestContext_UsesTestDeadlineAndCleansUp(t *testing.T) {
	deadline := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	fake := &fakeTest{deadline: deadline, hasDeadline: true}
	ctx := Context(fake, context.Background())
	got, ok := ctx.Deadline()
	if !ok || !got.Equal(deadline.Add(-5*time.Second)) {
		t.Fatalf("deadline=%v present=%v", got, ok)
	}
	fake.cleanup()
	if ctx.Err() != context.Canceled {
		t.Fatalf("cleanup context error=%v", ctx.Err())
	}
}

func TestContext_ShortDeadlineRemainsLive(t *testing.T) {
	deadline := time.Now().Add(3 * time.Second)
	fake := &fakeTest{deadline: deadline, hasDeadline: true}
	ctx := Context(fake, context.Background())
	defer fake.cleanup()
	got, ok := ctx.Deadline()
	if !ok || !got.After(time.Now()) || !got.Before(deadline) || ctx.Err() != nil {
		t.Fatalf("deadline=%v present=%v error=%v", got, ok, ctx.Err())
	}
}

func TestContext_UsesDefaultWhenNoDeadline(t *testing.T) {
	fake := &fakeTest{}
	before := time.Now()
	ctx := Context(fake, context.Background())
	defer fake.cleanup()
	deadline, ok := ctx.Deadline()
	if !ok || deadline.Before(before.Add(2*time.Minute)) || deadline.After(time.Now().Add(2*time.Minute)) {
		t.Fatalf("deadline=%v present=%v", deadline, ok)
	}
}

func TestContext_PropagatesParentCancellation(t *testing.T) {
	fake := &fakeTest{}
	parent, cancel := context.WithCancel(context.Background())
	ctx := Context(fake, parent)
	defer fake.cleanup()
	cancel()
	if ctx.Err() != context.Canceled {
		t.Fatalf("context error=%v", ctx.Err())
	}
}

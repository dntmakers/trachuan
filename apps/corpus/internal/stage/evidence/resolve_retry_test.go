package evidence

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestResolve_WorkshopConnectionFailurePreservesCause(t *testing.T) {
	f := newFixture(t, noneDecision())
	item, output, err := f.process()
	if err != nil {
		t.Fatal(err)
	}
	cause := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection lost")}
	f.queries.failure = cause
	_, err = f.stage.Resolve(context.Background(), f.env, f.run, item, *output.Artifact)
	var got *net.OpError
	if !errors.As(err, &got) || got != cause {
		t.Fatalf("connection failure lost: %v", err)
	}
}

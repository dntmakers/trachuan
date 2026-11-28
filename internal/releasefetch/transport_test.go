package releasefetch

import (
	"bytes"
	"context"
	"io"
	"reflect"
	"testing"
)

func TestTransport_ChecksVersionBeforeEveryCall(t *testing.T) {
	var calls [][]string
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		calls = append(calls, append([]string(nil), args...))
		if reflect.DeepEqual(args, []string{"version"}) {
			_, _ = io.WriteString(out, "Version:        1.3.6\n")
		}
		return nil
	}
	c := transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run, env: []string{"HOME=/private"}}
	if err := c.call(context.Background(), []string{"resolve", "example"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := c.call(context.Background(), []string{"manifest", "fetch"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"version"}, {"resolve", "example"}, {"version"}, {"manifest", "fetch"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls %q", calls)
	}
}
func TestTransport_RejectsConflictingVersions(t *testing.T) {
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		_, _ = io.WriteString(out, "Version: 1.3.7\nVersion: 1.3.6\n")
		return nil
	}
	c := transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}
	if c.call(context.Background(), []string{"resolve", "x"}, &bytes.Buffer{}) == nil {
		t.Fatal("accepted conflicting versions")
	}
}
func TestTransport_RejectsVersionMismatch(t *testing.T) {
	called := false
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		if len(args) == 1 {
			_, _ = io.WriteString(out, "Version: 1.3.7\n")
		} else {
			called = true
		}
		return nil
	}
	c := transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}
	if c.call(context.Background(), []string{"resolve", "x"}, &bytes.Buffer{}) == nil || called {
		t.Fatal("accepted wrong version")
	}
}

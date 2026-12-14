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
			_, _ = io.WriteString(out, "Version:        1.4.0\n")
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
	for _, output := range []string{
		"Version: 1.3.7\nVersion: 1.4.0\n",
		"Version: 1.4.0\nVersion: 1.3.7\n",
		"Version: 1.4.0\nVersion: 1.4.0\n",
	} {
		run := func(_ context.Context, _ string, _ []string, _ []string, out io.Writer) error {
			_, _ = io.WriteString(out, output)
			return nil
		}
		c := transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}
		if c.call(context.Background(), []string{"resolve", "x"}, &bytes.Buffer{}) == nil {
			t.Fatalf("accepted duplicate versions: %q", output)
		}
	}
}
func TestTransport_ORASVersionPin(t *testing.T) {
	for _, tc := range []struct {
		version string
		accept  bool
	}{
		{"1.4.0", true},
		{"1.3.6", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			called := false
			run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
				if reflect.DeepEqual(args, []string{"version"}) {
					_, _ = io.WriteString(out, "Version: "+tc.version+"\n")
				} else {
					called = true
				}
				return nil
			}
			c := transport{path: "/tool", kind: "oras", check: func(string) error { return nil }, run: run}
			err := c.call(context.Background(), []string{"resolve", "x"}, &bytes.Buffer{})
			if (err == nil) != tc.accept || called != tc.accept {
				t.Fatalf("version %s: error=%v, called=%t", tc.version, err, called)
			}
		})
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

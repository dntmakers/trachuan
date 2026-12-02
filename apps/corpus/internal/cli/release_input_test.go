package cli

import (
	"bytes"
	"context"
	"testing"

	"danny.vn/trachuan/internal/releasefetch"
)

func TestReleaseInput_DispatchAndUsage(t *testing.T) {
	var got releasefetch.Request
	call := func(_ context.Context, req releasefetch.Request) error { got = req; return nil }
	var errout bytes.Buffer
	if code := runReleaseInputWith(context.Background(), []string{"fetch", "vn", "20990101", "--out", "/tmp/out", "--local-dump", "/tmp/dump"}, &errout, call); code != 0 {
		t.Fatalf("unexpected error: %s", errout.String())
	}
	if got.Country != "vn" || got.Release != "20990101" || got.Out != "/tmp/out" || got.LocalDump != "/tmp/dump" {
		t.Fatalf("wrong request: %+v", got)
	}
	if code := runReleaseInputWith(context.Background(), []string{"fetch", "frameworks", "20990101", "--out", "/tmp/out"}, &errout, call); code != 0 || got.Country != "frameworks" || got.Release != "20990101" || got.Out != "/tmp/out" || got.LocalDump != "" {
		t.Fatalf("wrong frameworks request: %+v, code %d", got, code)
	}
	for _, args := range [][]string{{}, {"fetch", "vn", "20990101"}, {"fetch", "vn", "20990101", "--out", "/tmp/out", "--extra", "x"}, {"frameworks"}} {
		if runReleaseInputWith(context.Background(), args, &errout, call) != 2 {
			t.Fatalf("accepted invalid args %q", args)
		}
	}
}

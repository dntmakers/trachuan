package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releasefetch"
	"danny.vn/trachuan/internal/releaseverify"
)

func TestReleaseInput_VerifyMissingFiles(t *testing.T) {
	var out, errout bytes.Buffer
	code := runReleaseInput(context.Background(), []string{"verify", "vn", "20990101", "--manifest", "/nonexistent/manifest", "--bundle", "/nonexistent/bundle"}, &out, &errout)
	if code != 1 || out.Len() != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out.String(), errout.String())
	}
}

func TestReleaseInput_VerifyAndRefresh(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "manifest")
	bundle := filepath.Join(dir, "bundle")
	if err := os.WriteFile(manifest, []byte("input manifest"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundle, []byte("input bundle"), 0600); err != nil {
		t.Fatal(err)
	}
	refreshed := 0
	ops := releaseInputOps{
		refresh: func(context.Context) error { refreshed++; return nil },
		verify: func(_ context.Context, kind releaseverify.Kind, country, rel string, m, b []byte) (*releaseverify.Result, error) {
			if rel != "20990101" || string(m) != "input manifest" || string(b) != "input bundle" || (country == "vn" && kind != releaseverify.Law) || (country == "" && kind != releaseverify.Frameworks) || (country != "vn" && country != "") {
				return nil, errors.New("wrong identity or input")
			}
			return &releaseverify.Result{ManifestBytes: []byte("verified bytes\n")}, nil
		},
	}
	for _, country := range []string{"vn", "frameworks", "wrong"} {
		var out, errout bytes.Buffer
		code := runReleaseInputOps(context.Background(), []string{"verify", country, "20990101", "--manifest", manifest, "--bundle", bundle}, &out, &errout, ops)
		if country == "wrong" {
			if code != 1 || out.Len() != 0 {
				t.Fatalf("wrong identity: code %d, output %q", code, out.String())
			}
		} else if code != 0 || out.String() != "verified bytes\n" {
			t.Fatalf("%s: code %d, output %q, error %q", country, code, out.String(), errout.String())
		}
	}
	if refreshed != 0 {
		t.Fatal("verify refreshed trust")
	}
	var out, errout bytes.Buffer
	if code := runReleaseInputOps(context.Background(), []string{"trust-refresh"}, &out, &errout, ops); code != 0 || refreshed != 1 || out.Len() != 0 {
		t.Fatalf("refresh: code %d, calls %d, output %q", code, refreshed, out.String())
	}
	ops.refresh = func(context.Context) error { return errors.New("refresh failed") }
	if code := runReleaseInputOps(context.Background(), []string{"trust-refresh"}, &out, &errout, ops); code != 1 || out.Len() != 0 {
		t.Fatalf("failed refresh: %d, %q", code, out.String())
	}
	ops.verify = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return nil, errors.New("missing managed root")
	}
	errout.Reset()
	if code := runReleaseInputOps(context.Background(), []string{"verify", "vn", "20990101", "--manifest", manifest, "--bundle", bundle}, &out, &errout, ops); code != 1 || out.Len() != 0 || !strings.Contains(errout.String(), "trust-refresh") {
		t.Fatalf("missing root: %d, %q, %q", code, out.String(), errout.String())
	}
	for _, path := range []string{manifest, bundle} {
		if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 2*1024*1024+1), 0600); err != nil {
			t.Fatal(err)
		}
		if code := runReleaseInputOps(context.Background(), []string{"verify", "vn", "20990101", "--manifest", manifest, "--bundle", bundle}, &out, &errout, ops); code != 1 || out.Len() != 0 {
			t.Fatalf("oversized: %d, %q", code, out.String())
		}
		if err := os.WriteFile(path, []byte("input "+filepath.Base(path)), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

type failingReleaseOutput struct{}

func (failingReleaseOutput) Write(p []byte) (int, error) {
	return len(p) / 2, errors.New("write failed")
}

func TestReleaseInput_VerifyWriteFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "input")
	if err := os.WriteFile(path, []byte("input"), 0600); err != nil {
		t.Fatal(err)
	}
	ops := releaseInputOps{verify: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return &releaseverify.Result{ManifestBytes: []byte("verified")}, nil
	}}
	var errout bytes.Buffer
	code := runReleaseInputOps(context.Background(), []string{"verify", "vn", "20990101", "--manifest", path, "--bundle", path}, failingReleaseOutput{}, &errout, ops)
	if code != 1 || !strings.Contains(errout.String(), "write failed") {
		t.Fatalf("code = %d, stderr = %q", code, errout.String())
	}
}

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

func TestReleaseInput_FetchUnsettledOutputExitsThree(t *testing.T) {
	for _, cleaned := range []bool{true, false} {
		call := func(context.Context, releasefetch.Request) error {
			return fmt.Errorf("fetch: %w", &releasefetch.OutputUnsettledError{Cleaned: cleaned})
		}
		var errout bytes.Buffer
		code := runReleaseInputWith(context.Background(), []string{"fetch", "vn", "20990101", "--out", "/tmp/out"}, &errout, call)
		if code != 3 || !strings.Contains(errout.String(), "published but not durable or withdrawn") {
			t.Fatalf("cleaned %v: code = %d, stderr = %q", cleaned, code, errout.String())
		}
		hint := strings.Contains(errout.String(), "do not use the --out directory")
		if hint == cleaned {
			t.Fatalf("cleaned %v: wrong hint in %q", cleaned, errout.String())
		}
	}
	var errout bytes.Buffer
	plain := func(context.Context, releasefetch.Request) error { return errors.New("plain failure") }
	if code := runReleaseInputWith(context.Background(), []string{"fetch", "vn", "20990101", "--out", "/tmp/out"}, &errout, plain); code != 1 {
		t.Fatalf("plain failure code = %d", code)
	}
}

func TestReleaseInput_ImageFetch(t *testing.T) {
	var got releasefetch.Request
	call := func(_ context.Context, req releasefetch.Request) error { got = req; return nil }
	var errout bytes.Buffer
	if code := runReleaseInputWith(context.Background(), []string{"fetch", "image", "v0.1.1", "--out", "/tmp/out"}, &errout, call); code != 0 || got != (releasefetch.Request{Country: "image", Release: "v0.1.1", Out: "/tmp/out"}) {
		t.Fatalf("wrong image request: %+v, code %d, %s", got, code, errout.String())
	}
	err := fetchReleaseInput(context.Background(), releasefetch.Request{Country: "image", Release: "v0.1.1", Out: "/nonexistent/out", LocalDump: "/nonexistent/dump"})
	if err == nil || !strings.Contains(err.Error(), "local dump is not allowed for image releases") {
		t.Fatalf("image fetch did not reach the image path: %v", err)
	}
	errout.Reset()
	if code := runReleaseInputWith(context.Background(), []string{"fetch", "image"}, &errout, call); code != 2 || !strings.Contains(errout.String(), "fetch image <vX.Y.Z> --out <dir>") {
		t.Fatalf("usage %d: %q", code, errout.String())
	}
}

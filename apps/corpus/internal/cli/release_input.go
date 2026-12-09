package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/releasefetch"
	"danny.vn/trachuan/internal/releaseverify"
)

type releaseInputOps struct {
	fetch   func(context.Context, releasefetch.Request) error
	verify  func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error)
	refresh func(context.Context) error
}

func runReleaseInput(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runReleaseInputOps(ctx, args, stdout, stderr, releaseInputOps{fetchReleaseInput, releaseverify.Verify, releaseverify.Refresh})
}

func fetchReleaseInput(ctx context.Context, req releasefetch.Request) error {
	if req.Country == "image" {
		return releasefetch.FetchImage(ctx, req)
	}
	return releasefetch.Fetch(ctx, req)
}

func runReleaseInputWith(ctx context.Context, args []string, stderr io.Writer, fetch func(context.Context, releasefetch.Request) error) int {
	return runReleaseInputOps(ctx, args, io.Discard, stderr, releaseInputOps{fetch: fetch})
}

func runReleaseInputOps(ctx context.Context, args []string, stdout, stderr io.Writer, ops releaseInputOps) int {
	usage := func() int {
		_, _ = fmt.Fprintln(stderr, "usage: corpus release-input fetch <cc|frameworks> <rel> --out <dir> [--local-dump <file>] | fetch image <vX.Y.Z> --out <dir> | verify <cc|frameworks> <rel> --manifest <file> --bundle <file> | trust-refresh")
		return 2
	}
	if len(args) == 1 && args[0] == "trust-refresh" {
		if err := ops.refresh(ctx); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) < 3 {
		return usage()
	}
	switch args[0] {
	case "fetch":
		opts, err := options(args[3:], map[string]bool{"--out": true, "--local-dump": true})
		if err != nil || opts["--out"] == "" {
			return usage()
		}
		req := releasefetch.Request{Country: args[1], Release: args[2], Out: opts["--out"], LocalDump: opts["--local-dump"]}
		if err = ops.fetch(ctx, req); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			var unsettled *releasefetch.OutputUnsettledError
			if errors.As(err, &unsettled) {
				if !unsettled.Cleaned {
					_, _ = fmt.Fprintln(stderr, "do not use the --out directory; remove it before retrying")
				}
				return 3
			}
			return 1
		}
		return 0
	case "verify":
		opts, err := options(args[3:], map[string]bool{"--manifest": true, "--bundle": true})
		if err != nil || opts["--manifest"] == "" || opts["--bundle"] == "" {
			return usage()
		}
		manifest, err := readReleaseInput(opts["--manifest"], 1024*1024)
		if err == nil {
			var bundle []byte
			bundle, err = readReleaseInput(opts["--bundle"], 2*1024*1024)
			if err == nil {
				kind, country := releaseverify.Law, args[1]
				if country == "frameworks" {
					kind, country = releaseverify.Frameworks, ""
				}
				var result *releaseverify.Result
				result, err = ops.verify(ctx, kind, country, args[2], manifest, bundle)
				if err == nil {
					var n int
					n, err = stdout.Write(result.ManifestBytes)
					if err == nil && n != len(result.ManifestBytes) {
						err = io.ErrShortWrite
					}
				}
			}
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "release-input verify failed (check managed trust with trust-refresh): %v\n", err)
			return 1
		}
		return 0
	default:
		return usage()
	}
}

func readReleaseInput(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, fmt.Errorf("invalid input size: %s", path)
	}
	return data, nil
}

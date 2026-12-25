package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"danny.vn/trachuan/internal/frameworks/build"
	frameworkexport "danny.vn/trachuan/internal/frameworks/export"
	"danny.vn/trachuan/internal/releaseverify"
)

const frameworksExportUsage = "usage: corpus frameworks export <rel> --signed-release <dir> --out <dir>"

func parseFrameworkExportArgs(args []string) (string, string, string, error) {
	var rel, signedDir, outDir string
	var hasSigned, hasOut bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--signed-release":
			if hasSigned || i+1 >= len(args) {
				return "", "", "", fmt.Errorf("invalid --signed-release flag")
			}
			i++
			signedDir = args[i]
			hasSigned = true
		case strings.HasPrefix(arg, "--signed-release="):
			if hasSigned {
				return "", "", "", fmt.Errorf("duplicate --signed-release flag")
			}
			signedDir = strings.TrimPrefix(arg, "--signed-release=")
			hasSigned = true
		case arg == "--out":
			if hasOut || i+1 >= len(args) {
				return "", "", "", fmt.Errorf("invalid --out flag")
			}
			i++
			outDir = args[i]
			hasOut = true
		case strings.HasPrefix(arg, "--out="):
			if hasOut {
				return "", "", "", fmt.Errorf("duplicate --out flag")
			}
			outDir = strings.TrimPrefix(arg, "--out=")
			hasOut = true
		case strings.HasPrefix(arg, "-"):
			return "", "", "", fmt.Errorf("unknown flag")
		default:
			if rel != "" {
				return "", "", "", fmt.Errorf("unexpected argument")
			}
			rel = arg
		}
	}
	if rel == "" || !hasSigned || !hasOut || signedDir == "" || outDir == "" {
		return "", "", "", fmt.Errorf("missing required export arguments")
	}
	return rel, signedDir, outDir, nil
}

func runFrameworksExportWith(ctx context.Context, args []string, errout io.Writer, cfg build.Config, cfgErr error, runExport func(context.Context, frameworkexport.Request) error) int {
	rel, signedDir, outDir, err := parseFrameworkExportArgs(args)
	if err != nil {
		_, _ = fmt.Fprintln(errout, frameworksExportUsage)
		return 2
	}
	if !releaseverify.ValidFrameworksRelease(rel) {
		_, _ = fmt.Fprintln(errout, "invalid frameworks release")
		return 2
	}
	if cfgErr != nil {
		_, _ = fmt.Fprintln(errout, cfgErr)
		return 1
	}
	req := frameworkexport.Request{
		Rel:              rel,
		WorkDir:          cfg.WorkDir,
		SignedReleaseDir: signedDir,
		OutDir:           outDir,
	}
	if err = runExport(ctx, req); err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}

package ocrcheck

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type versionOutput struct{ bytes.Buffer }

func (b *versionOutput) Write(p []byte) (int, error) {
	if len(p) > 4096-b.Len() {
		return 0, errors.New("version output too large")
	}
	return b.Buffer.Write(p)
}

func parsePopplerVersion(output, tool string) (string, error) {
	first, _, _ := strings.Cut(output, "\n")
	prefix := tool + " version "
	if !strings.HasPrefix(first, prefix) {
		return "", rendererConfiguration()
	}
	version := strings.TrimPrefix(first, prefix)
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(version) {
		return "", rendererConfiguration()
	}
	return version, nil
}

func (p *PopplerRenderer) Versions(ctx context.Context) (string, string, error) {
	if err := p.Preflight(ctx); err != nil {
		return "", "", err
	}
	dir, err := os.MkdirTemp(p.TempDir, "trachuan-ocr-version-")
	if err != nil {
		return "", "", rendererConfiguration()
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", "", rendererConfiguration()
	}
	dir = realDir
	defer func() { _ = os.RemoveAll(dir) }()
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	versions := make([]string, 0, 2)
	for _, tool := range []struct{ path, name string }{{p.tools.info, "pdfinfo"}, {p.tools.raster, "pdftoppm"}} {
		var output versionOutput
		args := []string{"-p", sandboxProfile(tool.path, dir, p.tools.access), tool.path, "-v"}
		if _, err = runCommandCapture(probe, dir, p.tools.sandbox, args, io.Discard, &output); err != nil {
			return "", "", rendererConfiguration()
		}
		version, parseErr := parsePopplerVersion(output.String(), tool.name)
		if parseErr != nil {
			return "", "", parseErr
		}
		versions = append(versions, version)
	}
	return versions[0], versions[1], nil
}

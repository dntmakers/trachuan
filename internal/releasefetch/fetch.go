package releasefetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
)

type Request struct{ Country, Release, Out, LocalDump string }
type dumpMetadata struct {
	Object, SHA256 string
	Size           int64
}
type operations struct {
	refresh  func(context.Context) error
	artifact func(context.Context, string, string) ([]byte, []byte, error)
	verify   func(context.Context, string, string, []byte, []byte) (*releaseverify.Result, error)
	download func(context.Context, dumpMetadata, io.Writer, *staging) error
	space    func(*os.File, int64) error
}

func validRelease(country, rel string) bool {
	if country == "frameworks" {
		return releaseverify.ValidFrameworksRelease(rel)
	}
	if country != "vn" || !regexp.MustCompile(`^[0-9]{8}(?:_[1-9][0-9]*)?$`).MatchString(rel) || strings.HasPrefix(rel, "0000") {
		return false
	}
	_, err := time.Parse("20060102", rel[:8])
	return err == nil
}
func metadata(result *releaseverify.Result) (dumpMetadata, error) {
	var d dumpMetadata
	if result == nil {
		return d, errors.New("missing verified manifest")
	}
	value, ok := result.Manifest["dump"].(map[string]any)
	if !ok {
		return d, errors.New("invalid signed dump metadata")
	}
	d.Object, ok = value["object"].(string)
	if !ok {
		return d, errors.New("invalid signed dump metadata")
	}
	d.SHA256, ok = value["sha256"].(string)
	if !ok || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(d.SHA256) {
		return d, errors.New("invalid signed dump metadata")
	}
	number, ok := value["size"].(json.Number)
	if !ok {
		return d, errors.New("invalid signed dump metadata")
	}
	size, err := number.Int64()
	if err != nil || size <= 0 || size > 16*1024*1024*1024 {
		return d, errors.New("invalid signed dump size")
	}
	d.Size = size
	return d, nil
}
func fetch(ctx context.Context, req Request, ops operations) (resultErr error) {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("fetch cancelled: %w", err)
	}
	if !validRelease(req.Country, req.Release) {
		return errors.New("invalid release identity")
	}
	if req.Country == "frameworks" && req.LocalDump != "" {
		return errors.New("local dump is not allowed for frameworks")
	}
	if req.Country == "frameworks" {
		if !filepath.IsAbs(req.Out) || filepath.Clean(req.Out) != req.Out {
			return errors.New("invalid output path")
		}
		if _, err := build.CheckedDirectory(req.Out); err != nil {
			return fmt.Errorf("unsafe frameworks output: %w", err)
		}
	}
	stage, err := newStaging(req.Out)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := stage.close(); closeErr != nil {
			resultErr = errors.Join(resultErr, closeErr)
		}
	}()
	stage.pairOnly = req.Country == "frameworks"
	var local *os.File
	if req.LocalDump != "" {
		local, err = openLocal(req.LocalDump)
		if err != nil {
			return err
		}
		defer func() {
			if closeErr := local.Close(); closeErr != nil {
				resultErr = errors.Join(resultErr, closeErr)
			}
		}()
	}
	if err = ops.refresh(ctx); err != nil {
		return fmt.Errorf("refresh trust: %w", err)
	}
	manifest, bundle, err := ops.artifact(ctx, req.Country, req.Release)
	if err != nil {
		return fmt.Errorf("fetch artifact: %w", err)
	}
	verified, err := ops.verify(ctx, req.Country, req.Release, manifest, bundle)
	if err != nil {
		return fmt.Errorf("verify artifact: %w", err)
	}
	if verified == nil {
		return errors.New("missing verified manifest")
	}
	if req.Country == "frameworks" {
		for _, item := range []struct {
			name string
			data []byte
		}{{"manifest.json", verified.ManifestBytes}, {"manifest.sigstore.json", verified.BundleBytes}} {
			if err = writeStaged(stage, item.name, item.data); err != nil {
				return err
			}
		}
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("fetch cancelled: %w", err)
		}
		return stage.publish()
	}
	d, err := metadata(verified)
	if err != nil {
		return err
	}
	if d.Object != req.Country+"/"+req.Release+"/corpus.dump" {
		return errors.New("signed object identity mismatch")
	}
	if err = ops.space(stage.parent, d.Size); err != nil {
		return err
	}
	for _, item := range []struct {
		name string
		data []byte
	}{{"manifest.json", verified.ManifestBytes}, {"manifest.sigstore.json", verified.BundleBytes}} {
		if err = writeStaged(stage, item.name, item.data); err != nil {
			return err
		}
	}
	out, err := stage.create("corpus.dump")
	if err != nil {
		return err
	}
	hash := sha256.New()
	writer := &dumpWriter{out: io.MultiWriter(out, hash), remaining: d.Size}
	if local != nil {
		err = copyDump(writer, contextReader{ctx: ctx, source: local}, d.Size, d.SHA256)
	} else {
		err = ops.download(ctx, d, writer, stage)
	}
	if err == nil && (writer.remaining != 0 || hex.EncodeToString(hash.Sum(nil)) != d.SHA256) {
		err = errors.New("dump size or hash mismatch")
	}
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return errors.New("cannot close staged dump")
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("fetch cancelled: %w", err)
	}
	return stage.publish()
}

type contextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r contextReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(data)
}

type dumpWriter struct {
	out       io.Writer
	remaining int64
}

func (w *dumpWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining {
		return 0, errors.New("dump exceeds signed size")
	}
	n, err := w.out.Write(data)
	w.remaining -= int64(n)
	return n, err
}
func writeStaged(s *staging, name string, data []byte) error {
	f, err := s.create(name)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("cannot write staged file")
	}
	return nil
}

type imageOperations struct {
	refresh  func(context.Context) error
	artifact func(context.Context, string) ([]byte, []byte, []byte, error)
	verify   func(context.Context, string, []byte, []byte, []byte) (*releaseverify.ImageResult, error)
}

func fetchImage(ctx context.Context, req Request, ops imageOperations) (resultErr error) {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("fetch cancelled: %w", err)
	}
	if req.Country != "image" || !releaseverify.ValidImageRelease(req.Release) {
		return errors.New("invalid release identity")
	}
	if req.LocalDump != "" {
		return errors.New("local dump is not allowed for image releases")
	}
	stage, err := newStaging(req.Out)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := stage.close(); closeErr != nil {
			resultErr = errors.Join(resultErr, closeErr)
		}
	}()
	stage.image = true
	if err = ops.refresh(ctx); err != nil {
		return fmt.Errorf("refresh trust: %w", err)
	}
	manifest, bundle, hostBundle, err := ops.artifact(ctx, req.Release)
	if err != nil {
		return fmt.Errorf("fetch artifact: %w", err)
	}
	verified, err := ops.verify(ctx, req.Release, manifest, bundle, hostBundle)
	if err != nil {
		return fmt.Errorf("verify artifact: %w", err)
	}
	if verified == nil {
		return errors.New("missing verified manifest")
	}
	for _, item := range []struct {
		name string
		data []byte
	}{{"manifest.json", verified.ManifestBytes}, {"manifest.sigstore.json", verified.BundleBytes}, {"host-bundle.tar.gz", verified.HostBundle}} {
		if err = writeStaged(stage, item.name, item.data); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("fetch cancelled: %w", err)
	}
	return stage.publish()
}

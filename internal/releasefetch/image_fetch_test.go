//go:build darwin

package releasefetch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func imageOps(t *testing.T, verifyErr error) (imageOperations, *[]string) {
	t.Helper()
	var steps []string
	ops := imageOperations{
		refresh: func(context.Context) error { steps = append(steps, "refresh"); return nil },
		artifact: func(_ context.Context, tag string) ([]byte, []byte, []byte, error) {
			steps = append(steps, "artifact "+tag)
			return []byte("fetched manifest"), []byte("fetched bundle"), []byte("fetched host bundle"), nil
		},
		verify: func(_ context.Context, tag string, m, b, h []byte) (*releaseverify.ImageResult, error) {
			steps = append(steps, "verify "+tag+" "+string(m)+" "+string(b)+" "+string(h))
			if verifyErr != nil {
				return nil, verifyErr
			}
			return &releaseverify.ImageResult{Result: releaseverify.Result{ManifestBytes: []byte("verified manifest"), BundleBytes: []byte("verified bundle")}, HostBundle: []byte("verified host bundle")}, nil
		},
	}
	return ops, &steps
}

func TestFetchImage_PublishesVerifiedRelease(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "release")
	ops, steps := imageOps(t, nil)
	if err = fetchImage(context.Background(), Request{Country: "image", Release: "v0.1.1", Out: out}, ops); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*steps, []string{"refresh", "artifact v0.1.1", "verify v0.1.1 fetched manifest fetched bundle fetched host bundle"}) {
		t.Fatalf("steps %q", *steps)
	}
	for name, want := range map[string]string{"manifest.json": "verified manifest", "manifest.sigstore.json": "verified bundle", "host-bundle.tar.gz": "verified host bundle"} {
		info, statErr := os.Lstat(filepath.Join(out, name))
		data, readErr := os.ReadFile(filepath.Join(out, name))
		if statErr != nil || readErr != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || string(data) != want {
			t.Fatalf("%s: %v %v %q", name, statErr, readErr, data)
		}
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 3 {
		t.Fatalf("output entries %d: %v", len(entries), err)
	}
	if entries, err = os.ReadDir(root); err != nil || len(entries) != 1 {
		t.Fatal("staging directory left behind")
	}
}

func TestFetchImage_RefusesBeforePublishing(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(root, "existing")
	if err = os.Mkdir(existing, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		req       Request
		verifyErr error
		steps     int
	}{
		{"local dump", Request{Country: "image", Release: "v0.1.1", Out: filepath.Join(root, "out"), LocalDump: filepath.Join(root, "dump")}, nil, 0},
		{"two-part tag", Request{Country: "image", Release: "v0.1", Out: filepath.Join(root, "out")}, nil, 0},
		{"tag without v", Request{Country: "image", Release: "0.1.1", Out: filepath.Join(root, "out")}, nil, 0},
		{"wrong kind", Request{Country: "vn", Release: "v0.1.1", Out: filepath.Join(root, "out")}, nil, 0},
		{"relative output", Request{Country: "image", Release: "v0.1.1", Out: "out"}, nil, 0},
		{"existing output", Request{Country: "image", Release: "v0.1.1", Out: existing}, nil, 0},
		{"verification failure", Request{Country: "image", Release: "v0.1.1", Out: filepath.Join(root, "out")}, errors.New("bad signature"), 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, steps := imageOps(t, tc.verifyErr)
			if fetchErr := fetchImage(context.Background(), tc.req, ops); fetchErr == nil || len(*steps) != tc.steps {
				t.Fatalf("error %v after steps %q", fetchErr, *steps)
			}
			entries, readErr := os.ReadDir(root)
			if readErr != nil || len(entries) != 1 || entries[0].Name() != "existing" {
				t.Fatal("partial output left behind")
			}
		})
	}
	ops, _ := imageOps(t, nil)
	ops.verify = func(context.Context, string, []byte, []byte, []byte) (*releaseverify.ImageResult, error) {
		return nil, nil
	}
	if err = fetchImage(context.Background(), Request{Country: "image", Release: "v0.1.1", Out: filepath.Join(root, "out")}, ops); err == nil || !strings.Contains(err.Error(), "missing verified") {
		t.Fatalf("accepted a missing verification result: %v", err)
	}
}

func TestStaging_ImageEntriesAreExact(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		files []string
	}{
		{"missing host bundle", []string{"manifest.json", "manifest.sigstore.json"}},
		{"corpus dump instead", []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"}},
		{"extra dump", []string{"manifest.json", "manifest.sigstore.json", "host-bundle.tar.gz", "corpus.dump"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := newStaging(filepath.Join(root, "out"))
			if err != nil {
				t.Fatal(err)
			}
			s.image = true
			for _, name := range tc.files {
				if err = os.WriteFile(filepath.Join(s.path, name), []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err = s.publish(); err == nil {
				t.Fatal("published inexact image entries")
			}
			if err = s.close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStaging_CreateNamesFollowKind(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		image   bool
		file    string
		allowed bool
	}{
		{"corpus host bundle", false, "host-bundle.tar.gz", false},
		{"corpus dump", false, "corpus.dump", true},
		{"corpus AWS configuration", false, ".aws-config", true},
		{"image host bundle", true, "host-bundle.tar.gz", true},
		{"image manifest", true, "manifest.json", true},
		{"image signature", true, "manifest.sigstore.json", true},
		{"image dump", true, "corpus.dump", false},
		{"image AWS configuration", true, ".aws-config", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := newStaging(filepath.Join(root, "out"))
			if err != nil {
				t.Fatal(err)
			}
			s.image = tc.image
			f, createErr := s.create(tc.file)
			if createErr == nil {
				_ = f.Close()
			}
			if (createErr == nil) != tc.allowed {
				t.Fatalf("create %s: %v", tc.file, createErr)
			}
			if err = s.close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

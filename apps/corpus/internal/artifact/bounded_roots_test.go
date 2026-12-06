package artifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
)

type boundedRootFixture struct {
	dir, viaAncestor, viaLink string
	hash                      string
	manifestLen               int64
}

func newBoundedRootFixture(t *testing.T) boundedRootFixture {
	t.Helper()
	parent := extentTempDir(t)
	dir := filepath.Join(parent, "artifact")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("data")
	if err := os.WriteFile(filepath.Join(dir, "item"), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf("%x  item\n", sha256.Sum256(data)))
	if err := os.WriteFile(filepath.Join(dir, manifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	ancestor := filepath.Join(parent, "ancestor")
	if err := os.Symlink(parent, ancestor); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	return boundedRootFixture{
		dir:         dir,
		viaAncestor: filepath.Join(ancestor, "artifact"),
		viaLink:     link,
		hash:        fmt.Sprintf("%x", sha256.Sum256(manifest)),
		manifestLen: int64(len(manifest)),
	}
}

func drain(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err }

func drainNamed(string, string, io.Reader) error { return nil }

func boundedRootCalls(f boundedRootFixture) map[string]func(ctx context.Context, dir string) error {
	limits := map[string]int64{"item": 8}
	return map[string]func(context.Context, string) error{
		"ReadVerifiedMemberBounded": func(ctx context.Context, dir string) error {
			_, _, _, err := ReadVerifiedMemberBounded(ctx, dir, "item", f.hash, f.manifestLen, 8)
			return err
		},
		"ReadVerifiedMemberBoundedStrict": func(ctx context.Context, dir string) error {
			_, _, _, err := ReadVerifiedMemberBoundedStrict(ctx, dir, "item", f.hash, f.manifestLen, 8)
			return err
		},
		"StreamVerifiedMemberBounded": func(ctx context.Context, dir string) error {
			_, _, err := StreamVerifiedMemberBounded(ctx, dir, "item", f.hash, f.manifestLen, 8, drain)
			return err
		},
		"StreamVerifiedMemberBoundedStrict": func(ctx context.Context, dir string) error {
			_, _, err := StreamVerifiedMemberBoundedStrict(ctx, dir, "item", f.hash, f.manifestLen, 8, drain)
			return err
		},
		"VerifyArtifactBounded": func(ctx context.Context, dir string) error {
			return VerifyArtifactBounded(ctx, dir, f.hash, f.manifestLen, limits)
		},
		"VerifyArtifactBoundedStream": func(ctx context.Context, dir string) error {
			return VerifyArtifactBoundedStream(ctx, dir, f.hash, f.manifestLen, limits, func(_, _ string, r io.Reader) error { return drain(r) })
		},
		"VerifyArtifactBoundedStreamFinal": func(ctx context.Context, dir string) error {
			return VerifyArtifactBoundedStreamFinal(ctx, dir, f.hash, f.manifestLen, limits, func(_, _ string, r io.Reader) error { return drain(r) })
		},
	}
}

func TestBoundedRoots_RejectSymlinkedPaths(t *testing.T) {
	f := newBoundedRootFixture(t)
	for name, call := range boundedRootCalls(f) {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background(), f.dir); err != nil {
				t.Fatalf("real directory: %v", err)
			}
			if err := call(context.Background(), f.viaLink); err == nil {
				t.Fatal("accepted symlink directory")
			}
			if err := call(context.Background(), f.viaAncestor); err == nil {
				t.Fatal("accepted symlink ancestor")
			}
			t.Chdir(filepath.Dir(f.dir))
			if err := call(context.Background(), "artifact"); err != nil {
				t.Fatalf("relative directory: %v", err)
			}
			if err := call(context.Background(), "artifact/.."); err == nil {
				t.Fatal("accepted parent component")
			}
		})
	}
}

func TestBoundedRoots_RejectNilContext(t *testing.T) {
	f := newBoundedRootFixture(t)
	for name, call := range boundedRootCalls(f) {
		t.Run(name, func(t *testing.T) {
			var ctx context.Context
			if err := call(ctx, f.dir); err == nil {
				t.Fatal("accepted nil context")
			}
		})
	}
	dir, hash, pins := capsuleFixture(t, false)
	var ctx context.Context
	if err := VerifyCapsule(ctx, dir, hash, pins, func(string, io.Reader) error { return nil }); err == nil {
		t.Fatal("capsule accepted nil context")
	}
	s := boundedPublicationTestStore(t)
	_, err := s.PublishBoundedValidated(ctx, "evidence", fmt.Sprintf("%064d", 1), fmt.Sprintf("%064d", 2), 1024, map[string]int64{"item": 8}, func(string) error { return nil }, func(string, string) error { return nil })
	if err == nil {
		t.Fatal("publish accepted nil context")
	}
}

func TestBoundedRoots_CapsuleAndPublishRejectSymlinkedRoots(t *testing.T) {
	parent := extentTempDir(t)
	dir, hash, pins := capsuleFixture(t, false)
	link := filepath.Join(parent, "capsule-link")
	if err := os.Symlink(filepath.Dir(dir), link); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCapsule(context.Background(), filepath.Join(link, filepath.Base(dir)), hash, pins, func(_ string, r io.Reader) error { return drain(r) }); err == nil {
		t.Fatal("capsule accepted symlink ancestor")
	}
	real := filepath.Join(parent, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(parent, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	s := Store{Root: filepath.Join(alias, "store")}
	_, err := s.PublishBoundedValidated(context.Background(), "evidence", fmt.Sprintf("%064d", 1), fmt.Sprintf("%064d", 2), 1024, map[string]int64{"item": 8}, func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "item"), []byte("data"), 0600)
	}, func(string, string) error { return nil })
	if err == nil {
		t.Fatal("publish accepted symlink ancestor in store root")
	}
}

func TestBoundedRoots_RejectNoncanonicalMembers(t *testing.T) {
	f := newBoundedRootFixture(t)
	for _, name := range []string{"a/./b", "a//b", "child/..", "./item", "item/", "../item", "/item", manifestName, "a\nb", "."} {
		t.Run(name, func(t *testing.T) {
			if _, _, _, err := ReadVerifiedMemberBoundedStrict(context.Background(), f.dir, name, f.hash, f.manifestLen, 8); err == nil {
				t.Error("strict read accepted name")
			}
			if _, _, err := StreamVerifiedMemberBounded(context.Background(), f.dir, name, f.hash, f.manifestLen, 8, drain); err == nil {
				t.Error("stream accepted name")
			}
			if _, _, err := StreamVerifiedMemberBoundedStrict(context.Background(), f.dir, name, f.hash, f.manifestLen, 8, drain); err == nil {
				t.Error("strict stream accepted name")
			}
			limits := map[string]int64{name: 8}
			if err := VerifyArtifactBounded(context.Background(), f.dir, f.hash, f.manifestLen, limits); err == nil {
				t.Error("verify accepted limit name")
			}
			if err := VerifyArtifactBoundedStream(context.Background(), f.dir, f.hash, f.manifestLen, limits, drainNamed); err == nil {
				t.Error("stream verify accepted limit name")
			}
			if err := VerifyArtifactBoundedStreamFinal(context.Background(), f.dir, f.hash, f.manifestLen, limits, drainNamed); err == nil {
				t.Error("final stream verify accepted limit name")
			}
			s := boundedPublicationTestStore(t)
			if _, err := s.PublishBoundedValidated(context.Background(), "evidence", fmt.Sprintf("%064d", 1), fmt.Sprintf("%064d", 2), 1024, limits, func(string) error { return nil }, func(string, string) error { return nil }); err == nil {
				t.Error("publish accepted limit name")
			}
		})
	}
}

func TestBoundedRoots_ValidateLimits(t *testing.T) {
	f := newBoundedRootFixture(t)
	for _, tc := range []struct {
		name                        string
		manifestLimit, memberLimit  int64
		boundedFails, extentAllowed bool
	}{
		{"unlimited", -1, -1, true, true},
		{"negative manifest", -2, 8, true, false},
		{"negative member", f.manifestLen, -2, true, false},
		{"max manifest", math.MaxInt64, 8, true, false},
		{"max member", f.manifestLen, math.MaxInt64, true, false},
		{"exact", f.manifestLen, 4, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := StreamVerifiedMemberBounded(context.Background(), f.dir, "item", f.hash, tc.manifestLimit, tc.memberLimit, drain)
			if (err != nil) != tc.boundedFails {
				t.Errorf("stream error = %v, want failure %v", err, tc.boundedFails)
			}
			_, _, err = StreamVerifiedMemberBoundedStrict(context.Background(), f.dir, "item", f.hash, tc.manifestLimit, tc.memberLimit, drain)
			if (err != nil) != tc.boundedFails {
				t.Errorf("strict stream error = %v, want failure %v", err, tc.boundedFails)
			}
			_, _, _, err = ReadVerifiedMemberBounded(context.Background(), f.dir, "item", f.hash, tc.manifestLimit, tc.memberLimit)
			if (err == nil) != tc.extentAllowed {
				t.Errorf("read error = %v, want allowed %v", err, tc.extentAllowed)
			}
			err = VerifyArtifactBounded(context.Background(), f.dir, f.hash, tc.manifestLimit, map[string]int64{"item": tc.memberLimit})
			if (err != nil) != tc.boundedFails {
				t.Errorf("verify error = %v, want failure %v", err, tc.boundedFails)
			}
		})
	}
}

func TestBoundedRoots_VerifyArtifactBoundedAllowsOptionalLimits(t *testing.T) {
	f := newBoundedRootFixture(t)
	if err := VerifyArtifactBounded(context.Background(), f.dir, f.hash, f.manifestLen, map[string]int64{"item": 8, "optional": 8}); err != nil {
		t.Fatalf("rejected absent optional member: %v", err)
	}
	if err := VerifyArtifactBounded(context.Background(), f.dir, f.hash, f.manifestLen, map[string]int64{"optional": 8}); err == nil {
		t.Fatal("accepted manifest member without limit")
	}
	if err := os.WriteFile(filepath.Join(f.dir, "optional"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyArtifactBounded(context.Background(), f.dir, f.hash, f.manifestLen, map[string]int64{"item": 8, "optional": 8}); err == nil {
		t.Fatal("accepted unlisted file present in directory")
	}
}

func TestBoundedRoots_StreamAndPublishRequireExactSet(t *testing.T) {
	f := newBoundedRootFixture(t)
	limits := map[string]int64{"item": 8, "optional": 8}
	called := false
	consume := func(string, string, io.Reader) error { called = true; return nil }
	if err := VerifyArtifactBoundedStream(context.Background(), f.dir, f.hash, f.manifestLen, limits, consume); err == nil || called {
		t.Fatalf("stream accepted extra limit: called=%v err=%v", called, err)
	}
	if err := VerifyArtifactBoundedStreamFinal(context.Background(), f.dir, f.hash, f.manifestLen, limits, consume); err == nil || called {
		t.Fatalf("final stream accepted extra limit: called=%v err=%v", called, err)
	}
	s := boundedPublicationTestStore(t)
	_, err := s.PublishBoundedValidated(context.Background(), "evidence", fmt.Sprintf("%064d", 1), fmt.Sprintf("%064d", 2), 1024, limits, func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "item"), []byte("data"), 0600)
	}, func(string, string) error { return nil })
	if err == nil {
		t.Fatal("publish accepted candidate missing a limited member")
	}
}

func TestBoundedRoots_StreamRejectsPartialConsumer(t *testing.T) {
	f := newBoundedRootFixture(t)
	limits := map[string]int64{"item": 8}
	partial := func(_, _ string, r io.Reader) error {
		var b [1]byte
		_, err := r.Read(b[:])
		return err
	}
	if err := VerifyArtifactBoundedStream(context.Background(), f.dir, f.hash, f.manifestLen, limits, partial); err == nil {
		t.Fatal("stream accepted a consumer that read one byte")
	}
	if err := VerifyArtifactBoundedStreamFinal(context.Background(), f.dir, f.hash, f.manifestLen, limits, partial); err == nil {
		t.Fatal("final stream accepted a consumer that read one byte")
	}
}

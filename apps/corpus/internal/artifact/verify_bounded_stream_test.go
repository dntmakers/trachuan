package artifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyArtifactBoundedStream_ProvisionalMembers(t *testing.T) {
	s := boundedPublicationTestStore(t)
	result, err := s.Publish(context.Background(), "evidence", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
		if e := os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0600); e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(dir, "b"), []byte("b"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := s.Abs(result.Path)
	limits := map[string]int64{"a": 8, "b": 8}
	seen := map[string]string{}
	err = VerifyArtifactBoundedStream(context.Background(), dir, result.SHA256, 1024, limits, func(name, digest string, r io.Reader) error {
		data, e := io.ReadAll(r)
		if e != nil {
			return e
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			return fmt.Errorf("digest mismatch")
		}
		seen[name] = string(data)
		return nil
	})
	if err != nil || seen["a"] != "a" || seen["b"] != "b" {
		t.Fatalf("seen=%v err=%v", seen, err)
	}
	mutated := false
	err = VerifyArtifactBoundedStream(context.Background(), dir, result.SHA256, 1024, limits, func(_, _ string, r io.Reader) error {
		if _, e := io.Copy(io.Discard, r); e != nil {
			return e
		}
		if !mutated {
			mutated = true
			return os.WriteFile(filepath.Join(dir, "unexpected"), []byte("x"), 0600)
		}
		return nil
	})
	if err == nil {
		t.Fatal("accepted unlisted file introduced during callback")
	}
}

func TestVerifyArtifactBoundedStreamFinal_RejectsPostConsumptionChange(t *testing.T) {
	for _, mode := range []string{"rewrite", "replace"} {
		t.Run(mode, func(t *testing.T) {
			s := boundedPublicationTestStore(t)
			result, err := s.Publish(context.Background(), "evidence", strings.Repeat("e", 64), strings.Repeat("f", 64), func(dir string) error { return os.WriteFile(filepath.Join(dir, "item"), []byte("valid"), 0600) })
			if err != nil {
				t.Fatal(err)
			}
			dir := s.Abs(result.Path)
			path := filepath.Join(dir, "item")
			var provisional, committed string
			err = VerifyArtifactBoundedStreamFinal(context.Background(), dir, result.SHA256, 1024, map[string]int64{"item": 8}, func(_, _ string, r io.Reader) error {
				data, readErr := io.ReadAll(r)
				if readErr != nil {
					return readErr
				}
				provisional = string(data)
				if mode == "rewrite" {
					return os.WriteFile(path, []byte("alter"), 0600)
				}
				replacement := filepath.Join(s.Root, "replacement")
				if writeErr := os.WriteFile(replacement, []byte("alter"), 0600); writeErr != nil {
					return writeErr
				}
				return os.Rename(replacement, path)
			})
			if err == nil {
				committed = provisional
			}
			if err == nil || provisional != "valid" || committed != "" {
				t.Fatalf("accepted post-callback change: provisional=%q committed=%q err=%v", provisional, committed, err)
			}
		})
	}
}

func TestVerifyArtifactBoundedStream_Modes(t *testing.T) {
	for _, final := range []bool{false, true} {
		t.Run(fmt.Sprint(final), func(t *testing.T) {
			s := boundedPublicationTestStore(t)
			result, err := s.Publish(context.Background(), "evidence", strings.Repeat("1", 64), strings.Repeat("2", 64), func(dir string) error { return os.WriteFile(filepath.Join(dir, "item"), []byte("valid"), 0600) })
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			consume := func(_, _ string, r io.Reader) error { calls++; _, copyErr := io.Copy(io.Discard, r); return copyErr }
			if final {
				err = VerifyArtifactBoundedStreamFinal(context.Background(), s.Abs(result.Path), result.SHA256, 1024, map[string]int64{"item": 8}, consume)
			} else {
				err = VerifyArtifactBoundedStream(context.Background(), s.Abs(result.Path), result.SHA256, 1024, map[string]int64{"item": 8}, consume)
			}
			if err != nil || calls != 1 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestVerifyArtifactBoundedStream_ConsumptionOnly(t *testing.T) {
	s := boundedPublicationTestStore(t)
	result, err := s.Publish(context.Background(), "evidence", strings.Repeat("3", 64), strings.Repeat("4", 64), func(dir string) error { return os.WriteFile(filepath.Join(dir, "item"), []byte("valid"), 0600) })
	if err != nil {
		t.Fatal(err)
	}
	dir := s.Abs(result.Path)
	err = VerifyArtifactBoundedStream(context.Background(), dir, result.SHA256, 1024, map[string]int64{"item": 8}, func(_, _ string, r io.Reader) error {
		if _, copyErr := io.Copy(io.Discard, r); copyErr != nil {
			return copyErr
		}
		return os.WriteFile(filepath.Join(dir, "item"), []byte("alter"), 0600)
	})
	if err != nil {
		t.Fatalf("consumption-only verification: %v", err)
	}
}

func TestVerifyArtifactBoundedStream_ExactSet(t *testing.T) {
	s := boundedPublicationTestStore(t)
	result, err := s.Publish(context.Background(), "evidence", strings.Repeat("c", 64), strings.Repeat("d", 64), func(dir string) error { return os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0600) })
	if err != nil {
		t.Fatal(err)
	}
	called := false
	err = VerifyArtifactBoundedStream(context.Background(), s.Abs(result.Path), result.SHA256, 1024, map[string]int64{"a": 8, "b": 8}, func(string, string, io.Reader) error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("missing required member: called=%v err=%v", called, err)
	}
}

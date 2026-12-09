//go:build integration && faultinject

package proof

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func fakeBuild(content string) func(string) error {
	return func(target string) error {
		next := target + ".next"
		if err := os.WriteFile(next, []byte(content), 0o700); err != nil {
			return err
		}
		return os.Rename(next, target)
	}
}

func readBinary(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestProofBinary_PinsEachRunAgainstRebuilds(t *testing.T) {
	dir := t.TempDir()
	first, releaseFirst, err := proofBinary(dir, fakeBuild("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, releaseSecond, err := proofBinary(dir, fakeBuild("second"))
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()
	if got := readBinary(t, first); got != "first" {
		t.Errorf("first run binary = %q after rebuild, want first", got)
	}
	if got := readBinary(t, second); got != "second" {
		t.Errorf("second run binary = %q, want second", got)
	}
	releaseFirst()
	if _, err = os.Stat(filepath.Dir(first)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("released run directory remains: %v", err)
	}
	if got := readBinary(t, second); got != "second" {
		t.Errorf("second run binary = %q after first release, want second", got)
	}
}

func TestProofBinary_PruneSkipsRunReleasedAfterListing(t *testing.T) {
	dir := t.TempDir()
	abandoned, released := filepath.Join(dir, "run-abandoned"), filepath.Join(dir, "run-released")
	for _, run := range []string{abandoned, released} {
		if err := os.Mkdir(run, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	list := func(pattern string) ([]string, error) {
		runs, err := filepath.Glob(pattern)
		if err == nil {
			err = os.RemoveAll(released)
		}
		return runs, err
	}
	if err := pruneRuns(dir, list); err != nil {
		t.Fatalf("prune with a run released after listing: %v", err)
	}
	if _, err := os.Stat(abandoned); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("abandoned run directory remains: %v", err)
	}
}

func TestProofBinary_PrunesOnlyAbandonedRuns(t *testing.T) {
	dir := t.TempDir()
	live, releaseLive, err := proofBinary(dir, fakeBuild("live"))
	if err != nil {
		t.Fatal(err)
	}
	defer releaseLive()
	abandoned := filepath.Join(dir, "run-abandoned")
	if err = os.Mkdir(abandoned, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(abandoned, "corpus"), []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, releaseNext, err := proofBinary(dir, fakeBuild("next"))
	if err != nil {
		t.Fatal(err)
	}
	defer releaseNext()
	if _, err = os.Stat(abandoned); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("abandoned run directory remains: %v", err)
	}
	if got := readBinary(t, live); got != "live" {
		t.Errorf("live run binary = %q, want live", got)
	}
}

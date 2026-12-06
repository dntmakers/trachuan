package artifact

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func boundedPublicationTestStore(t *testing.T) Store {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return Store{Root: root}
}

func TestPublishBoundedValidated_RejectsInvalidWinner(t *testing.T) {
	ctx := context.Background()
	s := boundedPublicationTestStore(t)
	key := strings.Repeat("a", 64)
	recipe := strings.Repeat("b", 64)
	write := func(text string) func(string) error {
		return func(dir string) error { return os.WriteFile(filepath.Join(dir, "item"), []byte(text), 0600) }
	}
	winner, err := s.Publish(ctx, "evidence", key, recipe, write(strings.Repeat("x", 100)))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	_, err = s.PublishBoundedValidated(ctx, "evidence", key, recipe, 1024, map[string]int64{"item": 8}, write("new"), func(string, string) error { calls++; return nil })
	if err == nil {
		t.Fatal("accepted oversized existing winner")
	}
	if calls == 0 {
		t.Fatal("candidate was not validated")
	}
	content, readErr := os.ReadFile(filepath.Join(s.Abs(winner.Path), "item"))
	if readErr != nil || string(content) != strings.Repeat("x", 100) {
		t.Fatalf("winner changed: %v", readErr)
	}
	entries, readErr := os.ReadDir(filepath.Join(s.Root, ".tmp"))
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("staging not cleaned: %v %v", entries, readErr)
	}
}

func TestPublishBoundedValidated_ValidatesActualWinner(t *testing.T) {
	ctx := context.Background()
	s := boundedPublicationTestStore(t)
	key := strings.Repeat("c", 64)
	recipe := strings.Repeat("d", 64)
	write := func(text string) func(string) error {
		return func(dir string) error { return os.WriteFile(filepath.Join(dir, "item"), []byte(text), 0600) }
	}
	winner, err := s.Publish(ctx, "evidence", key, recipe, write("winner"))
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("reject winner")
	var observed []string
	_, err = s.PublishBoundedValidated(ctx, "evidence", key, recipe, 1024, map[string]int64{"item": 16}, write("candidate"), func(dir, digest string) error {
		data, readErr := ReadVerifiedFile(dir, "item", digest, 16)
		if readErr != nil {
			return readErr
		}
		observed = append(observed, string(data))
		if string(data) == "winner" {
			return sentinel
		}
		return nil
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("winner validator error=%v calls=%v", err, observed)
	}
	content, readErr := os.ReadFile(filepath.Join(s.Abs(winner.Path), "item"))
	if readErr != nil || string(content) != "winner" {
		t.Fatalf("winner changed: %v", readErr)
	}
}

func TestPublishBoundedValidated_RejectsValidatorMutation(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			ctx := context.Background()
			s := boundedPublicationTestStore(t)
			key := strings.Repeat("1", 64)
			recipe := strings.Repeat("2", 64)
			write := func(dir string) error { return os.WriteFile(filepath.Join(dir, "item"), []byte("valid"), 0600) }
			if existing {
				if _, err := s.Publish(ctx, "evidence", key, recipe, write); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			_, err := s.PublishBoundedValidated(ctx, "evidence", key, recipe, 1024, map[string]int64{"item": 8}, write, func(dir, _ string) error {
				calls++
				if !existing || calls == 2 {
					return os.WriteFile(filepath.Join(dir, "item"), []byte("alter"), 0600)
				}
				return nil
			})
			if err == nil {
				t.Fatal("accepted validator mutation")
			}
			if !existing {
				if _, statErr := os.Stat(filepath.Join(s.Root, "evidence", key+"-"+recipe)); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("published mutated candidate: %v", statErr)
				}
			}
		})
	}
}

func TestPublishBoundedValidated_ConcurrentWinner(t *testing.T) {
	s := boundedPublicationTestStore(t)
	key := strings.Repeat("3", 64)
	recipe := strings.Repeat("4", 64)
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	type outcome struct {
		result Result
		err    error
	}
	results := make(chan outcome, 2)
	for _, content := range []string{"first", "second"} {
		go func(text string) {
			r, err := s.PublishBoundedValidated(context.Background(), "evidence", key, recipe, 1024, map[string]int64{"item": 16}, func(dir string) error {
				if e := os.WriteFile(filepath.Join(dir, "item"), []byte(text), 0600); e != nil {
					return e
				}
				ready <- struct{}{}
				<-start
				return nil
			}, func(dir, digest string) error { _, e := ReadVerifiedFile(dir, "item", digest, 16); return e })
			results <- outcome{r, err}
		}(content)
	}
	<-ready
	<-ready
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		t.Fatalf("concurrent errors: %v %v", a.err, b.err)
	}
	if a.result.SHA256 != b.result.SHA256 || a.result.Adopted == b.result.Adopted {
		t.Fatalf("unexpected outcomes: %+v %+v", a.result, b.result)
	}
	entries, err := os.ReadDir(filepath.Join(s.Root, ".tmp"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("staging not cleaned: %v %v", entries, err)
	}
}

func TestPublishBoundedValidated_RejectsCandidateSetAndLimits(t *testing.T) {
	ctx := context.Background()
	s := boundedPublicationTestStore(t)
	key := strings.Repeat("e", 64)
	recipe := strings.Repeat("f", 64)
	for _, tc := range []struct {
		name          string
		files         map[string]string
		manifestLimit int64
	}{
		{"missing", map[string]string{}, 1024}, {"extra", map[string]string{"item": "ok", "extra": "x"}, 1024}, {"oversized", map[string]string{"item": "oversized"}, 1024}, {"manifest", map[string]string{"item": "ok"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.PublishBoundedValidated(ctx, "evidence", key, recipe, tc.manifestLimit, map[string]int64{"item": 2}, func(dir string) error {
				for name, data := range tc.files {
					if e := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); e != nil {
						return e
					}
				}
				return nil
			}, func(string, string) error { return nil })
			if err == nil {
				t.Fatal("accepted invalid candidate")
			}
			if _, statErr := os.Stat(filepath.Join(s.Root, "evidence", key+"-"+recipe)); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("published invalid candidate: %v", statErr)
			}
		})
	}
}

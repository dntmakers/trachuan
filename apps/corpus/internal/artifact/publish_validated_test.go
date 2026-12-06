package artifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishValidated(t *testing.T) {
	rejected := errors.New("rejected")
	for _, tc := range []struct {
		name, existing                                string
		reject, rejectCandidate, cancel, nilValidator bool
	}{
		{name: "fresh"}, {name: "fresh rejected", reject: true},
		{name: "winner", existing: "winner"}, {name: "winner rejected", existing: "winner", reject: true},
		{name: "candidate rejected with winner", existing: "winner", rejectCandidate: true},
		{name: "fresh canceled", cancel: true}, {name: "winner canceled", existing: "winner", cancel: true},
		{name: "nil validator", nilValidator: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Store{Root: t.TempDir()}
			var winner Result
			if tc.existing != "" {
				var err error
				winner, err = s.Publish(context.Background(), "fetch", hash("input"), hash("recipe"), writer(tc.existing))
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var seen []string
			validate := func(dir, sum string) error {
				got, err := Verify(dir)
				if err != nil || got != sum {
					t.Fatalf("invalid manifest: %q %q %v", got, sum, err)
				}
				data, err := os.ReadFile(filepath.Join(dir, "data"))
				if err != nil {
					t.Fatal(err)
				}
				seen = append(seen, string(data))
				if tc.cancel && (tc.existing == "" || string(data) == tc.existing) {
					cancel()
				}
				if tc.rejectCandidate || (tc.reject && (tc.existing == "" || string(data) == tc.existing)) {
					return rejected
				}
				return nil
			}
			if tc.nilValidator {
				validate = nil
			}
			result, err := s.PublishValidated(ctx, "fetch", hash("input"), hash("recipe"), writer("candidate"), validate)
			if tc.reject || tc.rejectCandidate || tc.cancel || tc.nilValidator {
				if err == nil || result != (Result{}) {
					t.Fatalf("result=%+v err=%v", result, err)
				}
				if (tc.reject || tc.rejectCandidate) && !errors.Is(err, rejected) {
					t.Fatalf("error: %v", err)
				}
				if tc.cancel && !errors.Is(err, context.Canceled) {
					t.Fatalf("error: %v", err)
				}
			} else if err != nil || result.Adopted != (tc.existing != "") {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if !tc.nilValidator {
				expected := 1
				if tc.existing != "" && !tc.rejectCandidate {
					expected = 2
				}
				if len(seen) != expected || seen[0] != "candidate" || (expected == 2 && seen[1] != "winner") {
					t.Fatalf("validated %v", seen)
				}
			}
			if tc.existing != "" {
				sum, verifyErr := Verify(s.Abs(winner.Path))
				if verifyErr != nil || sum != winner.SHA256 {
					t.Fatalf("winner changed: %v", verifyErr)
				}
			} else if tc.reject || tc.rejectCandidate || tc.cancel || tc.nilValidator {
				_, ok, openErr := s.Open("fetch", hash("input"), hash("recipe"))
				if openErr != nil || ok {
					t.Fatalf("unexpected artifact: %v %v", ok, openErr)
				}
			}
			entries, readErr := os.ReadDir(filepath.Join(s.Root, ".tmp"))
			if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
				t.Fatal(readErr)
			}
			if len(entries) != 0 {
				t.Fatalf("staging debris: %v", entries)
			}
		})
	}
}

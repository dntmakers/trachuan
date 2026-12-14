package pdftext

import (
	"context"
	"testing"
	"time"
)

func TestVersionCheck_RequiresExactCurrentVersion(t *testing.T) {
	for _, tc := range []struct {
		output string
		valid  bool
	}{
		{"pdftotext version 26.12.0\nCopyright\n", true},
		{"pdftotext version 26.11.0\n", false},
		{"pdftotext version 26.12.0-extra\n", false},
		{"pdftotext version 26.12.1\n", false},
	} {
		t.Run(tc.output, func(t *testing.T) {
			err := checkVersionWith(context.Background(), func(context.Context, []string, []byte, time.Duration, int, int) ([]byte, []byte, error) {
				return nil, []byte(tc.output), nil
			})
			if (err == nil) != tc.valid {
				t.Fatalf("version accepted = %v, want %v", err == nil, tc.valid)
			}
		})
	}
}

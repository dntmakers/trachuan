package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSGCache_RedactedErrors(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "private-page.html")
	cases := []struct {
		name, before, workers, want string
		cancelled                   bool
	}{
		{"workers", dir, "0", "workers must be between 1 and 16", false},
		{"input", secret, "1", "check input directories and page files", false},
		{"cancelled", dir, "1", "replay cancelled", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.cancelled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			var out, stderr bytes.Buffer
			code := Run(ctx, []string{"sg-cache", "replay", "--before", tc.before, "--after", dir, "--workers", tc.workers}, &out, &stderr)
			if code == 0 || out.Len() != 0 || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), dir) || strings.Contains(stderr.String(), "private-page.html") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), stderr.String())
			}
		})
	}
}

func TestSGCache_Replay(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "a.html"), []byte("page"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"sg-cache", "replay", "--before", dir, "--after", dir, "--workers", "2"}, &out, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var report struct {
		Offline bool `json:"offline"`
	}
	if err = json.Unmarshal(out.Bytes(), &report); err != nil || !report.Offline {
		t.Fatalf("report %s: %v", out.String(), err)
	}
	out.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"sg-cache", "replay", "--before", dir, "--after", dir, "--workers", "0"}, &out, &stderr); code == 0 || out.Len() != 0 {
		t.Fatalf("invalid input: %d %s", code, out.String())
	}
}

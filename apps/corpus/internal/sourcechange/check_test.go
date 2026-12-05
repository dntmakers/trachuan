package sourcechange

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/intake"
)

func reports(n int) []byte {
	items := make([]intake.Record, n)
	for i := range items {
		items[i] = intake.Record{Origin: "eval", OriginID: fmt.Sprintf("item-%04d", i), Kind: "wrong_text", Target: intake.Target{Key: "vn:vbpl:1"}, Claim: intake.Claim{Code: "reported"}}
	}
	return intake.Encode(items)
}

func decisions(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "- id: decision-%04d\n  kind: review_decision\n  target: {finding: 'sha256:%064x'}\n  claim: {reason_code: false_positive, reason: reason}\n  depends: {fingerprint: 'sha256:%064x', semantics: 1, first_rel: '20991118_1'}\n  reviewed: {date: '2099-11-18', by: primary, method: human}\n", i, i, i)
	}
	return []byte(b.String())
}

func decision(reason, fingerprint string) []byte {
	return []byte(fmt.Sprintf("- id: decision-abc\n  kind: review_decision\n  target: {finding: 'sha256:%s'}\n  claim: {reason_code: false_positive, reason: '%s'}\n  depends: {fingerprint: 'sha256:%s', semantics: 1, first_rel: '20991118_1'}\n  reviewed: {date: '2099-11-18', by: primary, method: human}\n", strings.Repeat("1", 64), reason, strings.Repeat(fingerprint, 64)))
}

func TestCheck_WholePullRequest(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "Test")
	if err := os.Mkdir(filepath.Join(dir, "sources"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sources", "vn-reports.yaml")
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		run("add", path)
		run("commit", "-qm", "change")
	}
	write(reports(0))
	base := run("rev-parse", "HEAD")
	write(reports(250))
	write([]byte(strings.ReplaceAll(string(reports(250)), "vn:vbpl:1", "vn:vbpl:2")))
	write(reports(500))
	if err := Check(dir, base, "HEAD"); err != nil {
		t.Fatal(err)
	}
	write(reports(501))
	if err := Check(dir, base, "HEAD"); err == nil {
		t.Fatal("501 changes passed")
	}
}

func TestCounts(t *testing.T) {
	for _, tc := range []struct {
		name, kind    string
		before, after []byte
		want          int
	}{
		{"500 reports", "reports", nil, reports(500), 500},
		{"501 reports", "reports", nil, reports(501), 501},
		{"deletions", "reports", reports(501), reports(1), 500},
		{"same report", "reports", reports(1), reports(1), 0},
		{"500 knowledge", "knowledge", nil, decisions(500), 500},
		{"501 knowledge", "knowledge", nil, decisions(501), 501},
		{"mapping key order", "knowledge", decision("reason", "2"), []byte(strings.Replace(string(decision("reason", "2")), "reason_code: false_positive, reason: 'reason'", "reason: 'reason', reason_code: false_positive", 1)), 0},
		{"depends change", "knowledge", decision("reason", "2"), decision("reason", "3"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := count("vn", tc.kind, tc.before, tc.after)
			if err != nil || got != tc.want {
				t.Fatalf("count = %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}

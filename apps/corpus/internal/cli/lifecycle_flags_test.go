package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/run"
)

func TestReportChoice_ReadsStartFlags(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts map[string]string
		want run.ReportChoice
	}{
		{"neither", map[string]string{}, run.ReportChoice{}},
		{"file", map[string]string{"--previous-report": "report.json"}, run.ReportChoice{Path: "report.json"}},
		{"file and release dir", map[string]string{"--previous-report": "report.json", "--previous-release-dir": "/tmp/rel"}, run.ReportChoice{Path: "report.json", ReleaseDir: "/tmp/rel"}},
		{"none", map[string]string{"--no-previous-report": "true"}, run.ReportChoice{None: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := reportChoice(tc.opts)
			if err != nil || got != tc.want {
				t.Fatalf("choice=%+v err=%v", got, err)
			}
		})
	}
	for _, opts := range []map[string]string{
		{"--previous-report": "x", "--no-previous-report": "true"},
		{"--previous-report": ""},
		{"--previous-release-dir": "/tmp/rel"},
		{"--previous-report": "x", "--previous-release-dir": ""},
		{"--previous-release-dir": "/tmp/rel", "--no-previous-report": "true"},
		{"--previous-report": "x", "--previous-release-dir": "/tmp/rel", "--no-previous-report": "true"},
	} {
		if _, err := reportChoice(opts); err == nil {
			t.Fatalf("accepted %v", opts)
		}
	}
}

func TestStartCLI_PreviousReleaseDirFlags(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"dir alone", []string{"start", "vn", "20990101_1", "--previous-release-dir", "/tmp/rel"}, "--previous-report"},
		{"dir with none", []string{"start", "vn", "20990101_1", "--previous-release-dir", "/tmp/rel", "--no-previous-report"}, "--no-previous-report"},
		{"both with none", []string{"start", "vn", "20990101_1", "--previous-report", "r.json", "--previous-release-dir", "/tmp/rel", "--no-previous-report"}, "--no-previous-report"},
		{"empty dir", []string{"start", "vn", "20990101_1", "--previous-report", "r.json", "--previous-release-dir", ""}, "needs a directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errout bytes.Buffer
			code := Run(context.Background(), tc.args, &out, &errout)
			if code != 2 || !strings.Contains(errout.String(), tc.want) {
				t.Fatalf("code=%d err=%q want %q", code, errout.String(), tc.want)
			}
		})
	}
}

func TestApplyStartFlags_PrintsDecisionNotice(t *testing.T) {
	var out bytes.Buffer
	var d run.Deps
	applyStartFlags(&d, run.ReportChoice{None: true}, &out)
	if !d.PreviousReport.None || d.Notice == nil {
		t.Fatalf("deps = %+v", d.PreviousReport)
	}
	d.Notice("previous report decision replaced: a -> b")
	if out.String() != "previous report decision replaced: a -> b\n" {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestStartCLI_RefusesBothFlagsBeforeConnecting(t *testing.T) {
	var out, errout bytes.Buffer
	code := Run(context.Background(), []string{"start", "vn", "20990101", "--previous-report", "r.json", "--no-previous-report"}, &out, &errout)
	if code != 2 || !strings.Contains(errout.String(), "--no-previous-report") {
		t.Fatalf("code=%d err=%s", code, errout.String())
	}
}

func TestStartCLI_AcceptsNoClassificationSetFlag(t *testing.T) {
	var out, errout bytes.Buffer
	code := Run(context.Background(), []string{"start", "vn", "20990101", "--no-classification-set", "--previous-report", "r.json", "--no-previous-report"}, &out, &errout)
	if code != 2 || !strings.Contains(errout.String(), "use only one of --previous-report") {
		t.Fatalf("code=%d err=%s", code, errout.String())
	}
}

func TestStartCLI_ClassificationSetAcceptsOnlyDigest(t *testing.T) {
	for _, tc := range []struct{ choice, want string }{
		{"/tmp/classification.json", "needs a SHA-256 digest"},
		{"", "needs a SHA-256 digest"},
		{strings.Repeat("a", 64), "use only one of --previous-report"},
	} {
		var out, errout bytes.Buffer
		code := Run(context.Background(), []string{"start", "vn", "20990101", "--classification-set", tc.choice, "--previous-report", "r.json", "--no-previous-report"}, &out, &errout)
		if code != 2 || !strings.Contains(errout.String(), tc.want) {
			t.Fatalf("choice=%q code=%d err=%s", tc.choice, code, errout.String())
		}
	}
}

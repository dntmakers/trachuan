package batchapi

import (
	"runtime/debug"
	"strings"
	"testing"
)

const buildCommit = "0123456789abcdef0123456789abcdef01234567"

func corpusBuild(settings ...string) *debug.BuildInfo {
	info := &debug.BuildInfo{Path: "danny.vn/trachuan/apps/corpus/cmd/corpus", Main: debug.Module{Path: "danny.vn/trachuan", Version: "(devel)"}}
	for _, setting := range settings {
		key, value, _ := strings.Cut(setting, "=")
		info.Settings = append(info.Settings, debug.BuildSetting{Key: key, Value: value})
	}
	return info
}

func TestCheckBuildIdentity_RequiresACleanStampedBuildAtTheCommit(t *testing.T) {
	stamped := []string{"-buildmode=exe", "vcs=git", "vcs.revision=" + buildCommit, "vcs.time=2026-12-09T00:00:00Z", "vcs.modified=false"}
	without := func(key string) []string {
		var out []string
		for _, s := range stamped {
			if !strings.HasPrefix(s, key+"=") {
				out = append(out, s)
			}
		}
		return out
	}
	with := func(key, value string) []string { return append(without(key), key+"="+value) }
	goRun := corpusBuild("-buildmode=exe")
	goRun.Path = "command-line-arguments"
	foreignModule := corpusBuild(stamped...)
	foreignModule.Main.Path = "example.com/fork"
	otherCommand := corpusBuild(stamped...)
	otherCommand.Path = "danny.vn/trachuan/apps/server/cmd/server"
	for _, tc := range []struct {
		name   string
		info   *debug.BuildInfo
		ok     bool
		accept bool
	}{
		{"clean build at the commit", corpusBuild(stamped...), true, true},
		{"no build information", nil, false, false},
		{"build information flag only", corpusBuild(stamped...), false, false},
		{"go run", goRun, true, false},
		{"go run inside the module", corpusBuild("-buildmode=exe"), true, false},
		{"foreign module", foreignModule, true, false},
		{"another command", otherCommand, true, false},
		{"no vcs", corpusBuild(without("vcs")...), true, false},
		{"another vcs", corpusBuild(with("vcs", "hg")...), true, false},
		{"no revision", corpusBuild(without("vcs.revision")...), true, false},
		{"another revision", corpusBuild(with("vcs.revision", strings.Repeat("f", 40))...), true, false},
		{"uppercase revision", corpusBuild(with("vcs.revision", strings.ToUpper(buildCommit))...), true, false},
		{"modified", corpusBuild(with("vcs.modified", "true")...), true, false},
		{"modified unknown", corpusBuild(without("vcs.modified")...), true, false},
		{"duplicate revision", corpusBuild(append(stamped, "vcs.revision="+strings.Repeat("f", 40))...), true, false},
		{"duplicate modified", corpusBuild(append(stamped, "vcs.modified=false")...), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckBuildIdentity(tc.info, tc.ok, buildCommit)
			if (err == nil) != tc.accept || (err != nil && contractCode(err) != CodeBinaryIdentity) {
				t.Fatalf("accept=%v: %v", err == nil, err)
			}
		})
	}
}

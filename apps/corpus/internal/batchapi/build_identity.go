package batchapi

import "runtime/debug"

const (
	corpusModule  = "danny.vn/trachuan"
	corpusCommand = "danny.vn/trachuan/apps/corpus/cmd/corpus"
)

func CheckBuildIdentity(info *debug.BuildInfo, ok bool, commit string) error {
	if !ok || info == nil || info.Main.Path != corpusModule || info.Path != corpusCommand {
		return contractError(CodeBinaryIdentity, "this binary is not the corpus command of "+corpusModule)
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		if _, seen := settings[s.Key]; seen {
			return contractError(CodeBinaryIdentity, "the binary repeats build setting "+s.Key)
		}
		settings[s.Key] = s.Value
	}
	switch {
	case settings["vcs"] != "git":
		return contractError(CodeBinaryIdentity, "the binary carries no git stamp; build it with go build -buildvcs=true, not go run")
	case settings["vcs.revision"] != commit:
		return contractError(CodeBinaryIdentity, "the binary was not built at the authorization's commit "+commit)
	case settings["vcs.modified"] != "false":
		return contractError(CodeBinaryIdentity, "the binary was not built from a clean checkout")
	}
	return nil
}

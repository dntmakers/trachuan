package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	runModeFile  = ".run-mode"
	ordinaryMode = "ordinary\n"
	trialMode    = "trial-retrieval-4\n"
)

func (o RunOptions) runMode() string {
	if o.TrialRetrieval4 {
		return trialMode
	}
	return ordinaryMode
}

func (o RunOptions) writeRunMode(base string) error {
	if err := writeFile(base, runModeFile, []byte(o.runMode())); err != nil {
		return fmt.Errorf("record run mode: %w", err)
	}
	return syncDirectory(base)
}

func (o RunOptions) checkRunMode(base string) error {
	data, err := readFileBounded(filepath.Join(base, runModeFile), int64(len(trialMode)))
	if err != nil || string(data) != o.runMode() {
		return fmt.Errorf("run mode missing or changed")
	}
	return nil
}

func (o RunOptions) bindRunMode(base string, entries []os.DirEntry) error {
	for _, entry := range entries {
		if entry.Name() == runModeFile {
			return o.checkRunMode(base)
		}
	}
	if len(entries) == 1 && entries[0].Name() == ".lock" {
		return o.writeRunMode(base)
	}
	if o.TrialRetrieval4 {
		return fmt.Errorf("run mode missing, use a new release")
	}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build"} {
		info, err := os.Lstat(filepath.Join(base, step))
		if err != nil || !info.IsDir() {
			return fmt.Errorf("run mode missing, use a new release")
		}
	}
	o.state.legacy = true
	return nil
}

func removeRunTemps(base string, entries []os.DirEntry) error {
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			if err := removeTemp(filepath.Join(base, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	runModeFile       = ".run-mode"
	runModeTemp       = ".tmp-run-mode"
	ordinaryMode      = "ordinary\n"
	trialMode         = "trial-retrieval-4\n"
	proofFixture2Mode = "proof-fixture-2\n"
	proofFixture4Mode = "proof-fixture-4\n"
)

func (o RunOptions) runMode() string {
	if o.modeOverride != "" {
		return o.modeOverride
	}
	if o.TrialRetrieval4 {
		return trialMode
	}
	return ordinaryMode
}

func (o RunOptions) syncModeDirectory(base string) error {
	if o.syncRunDir != nil {
		return o.syncRunDir(base)
	}
	return syncDirectory(base)
}

func (o RunOptions) writeRunMode(base string) error {
	if err := writeFile(base, runModeTemp, []byte(o.runMode())); err != nil {
		return fmt.Errorf("record run mode %s: %w", runModeTemp, err)
	}
	if err := o.syncModeDirectory(base); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(base, runModeTemp), filepath.Join(base, runModeFile)); err != nil {
		return hide("publish .run-mode", err)
	}
	return o.syncModeDirectory(base)
}

func (o RunOptions) checkRunMode(base string) error {
	data, err := readFileBounded(filepath.Join(base, runModeFile), int64(len(trialMode)))
	if err != nil {
		return fmt.Errorf("read run mode %s: %w", runModeFile, err)
	}
	if string(data) != ordinaryMode && string(data) != trialMode && (o.modeOverride == "" || string(data) != o.modeOverride) {
		return fmt.Errorf("invalid run mode in %s", runModeFile)
	}
	if string(data) != o.runMode() {
		return fmt.Errorf("run mode differs from %s", runModeFile)
	}
	return nil
}

func (o RunOptions) bindRunMode(base string, entries []os.DirEntry) error {
	fresh := true
	for _, entry := range entries {
		switch entry.Name() {
		case runModeFile:
			if err := o.checkRunMode(base); err != nil {
				return err
			}
			if err := removeRunTemps(base, entries); err != nil {
				return err
			}
			return o.syncModeDirectory(base)
		case ".lock", runModeTemp:
		default:
			fresh = false
		}
	}
	if fresh {
		return o.publishRunMode(base, entries)
	}
	if o.runMode() != ordinaryMode {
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

func (o RunOptions) publishRunMode(base string, entries []os.DirEntry) error {
	if err := removeRunTemps(base, entries); err != nil {
		return err
	}
	return o.writeRunMode(base)
}

func removeRunTemps(base string, entries []os.DirEntry) error {
	for _, entry := range entries {
		if entry.Name() == runModeTemp {
			if !entry.Type().IsRegular() {
				return unsafePathError{fmt.Errorf("invalid run mode temporary file %s", runModeTemp)}
			}
			if err := os.Remove(filepath.Join(base, runModeTemp)); err != nil {
				return hide("remove temporary run mode", err)
			}
		} else if strings.HasPrefix(entry.Name(), ".tmp-") {
			if err := removeTemp(filepath.Join(base, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

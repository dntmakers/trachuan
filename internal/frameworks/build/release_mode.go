package build

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func CheckSignableMode(base string) (string, error) {
	return checkSignableMode(base, parse.Default())
}

func checkSignableMode(base string, table parse.Table) (string, error) {
	base, err := checkedDir(base)
	if err != nil {
		return "", err
	}
	marker, err := readFileBounded(filepath.Join(base, runModeFile), int64(len(trialMode)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil && string(marker) != ordinaryMode {
		return "", fmt.Errorf("release run mode is not signable")
	}
	frozen, err := readSnapshotParseInputs(base, table)
	if err != nil {
		return "", err
	}
	if _, bound := frozen.manifest.Inputs[runModeFile]; bound {
		return "", fmt.Errorf("snapshot run mode is not signable")
	}
	if _, bound := frozen.manifest.Outputs[runModeFile]; bound {
		return "", fmt.Errorf("snapshot run mode is not signable")
	}
	inputs, err := snapshotInputsFrozen(frozen)
	if err != nil {
		return "", err
	}
	if err = validateFrozenSnapshot(frozen, stepRecipe("snapshot"), inputs); err != nil {
		return "", err
	}
	parseInputs, err := stepInputs(base, "parse", &frozen.manifestHash)
	if err != nil {
		return "", err
	}
	return stepInputHash(parseInputs), nil
}

func OrdinaryRetrievalVersion() int {
	return bootstrapRetrievalRecipe()["version"].(int)
}

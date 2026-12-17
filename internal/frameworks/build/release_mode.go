package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func CheckSignableMode(ctx context.Context, base string, options RunOptions, embedder Embedder) error {
	base, err := checkedDir(base)
	if err != nil {
		return err
	}
	marker, err := readFileBounded(filepath.Join(base, runModeFile), int64(len(trialMode)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && string(marker) != ordinaryMode {
		return fmt.Errorf("release run mode is not signable")
	}
	if absent, inspectErr := snapshotAbsent(base); inspectErr != nil {
		return inspectErr
	} else if absent {
		return fmt.Errorf("snapshot missing")
	}
	options.ParserTable = parse.Default()
	options.TrialRetrieval4 = false
	options.proofSnapshot = false
	options.state = &runState{parserTable: options.ParserTable, legacy: marker == nil}
	options.validateReleaseRecipe = true
	steps := []string{"snapshot"}
	if options.state.legacy {
		steps = append(steps, "parse", "relate", "chunk", "embed", "build")
	}
	request := DatabaseRequest{WorkDir: filepath.Dir(base), Rel: filepath.Base(base)}
	for _, step := range steps {
		if err = verifyStep(ctx, base, step, request, io.Discard, embedder, options); err != nil {
			return err
		}
	}
	return nil
}

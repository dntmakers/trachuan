package build

import "fmt"

const previousGoldenInput = "previous/golden.csv"

func freezePreviousGolden(work, dir string, stage *stagedOutputs, pred *verifiedPredecessor, inputs map[string]*string) error {
	if pred == nil || inputs["trachuan/golden.csv"] == nil {
		return nil
	}
	if !isLowerHex64(pred.caseHash) || *inputs["trachuan/golden.csv"] == pred.caseHash {
		return nil
	}
	raw, err := previousGolden(work, pred.rel, pred.caseHash)
	if err != nil || raw == nil {
		return err
	}
	if err = writeFile(dir, previousGoldenInput, raw, stage); err != nil {
		return err
	}
	inputs[previousGoldenInput] = &pred.caseHash
	return nil
}

func (frozen *snapshotParseInputs) boundPreviousGolden(current, previous string) ([]byte, error) {
	if _, exists := frozen.outputs[previousGoldenInput]; !exists {
		return nil, nil
	}
	if !isLowerHex64(current) || !isLowerHex64(previous) || current == previous {
		return nil, fmt.Errorf("unexpected previous golden CSV")
	}
	raw, err := frozen.read(previousGoldenInput, false)
	if err != nil || raw == nil || digest(raw) != previous {
		return nil, fmt.Errorf("previous golden CSV digest mismatch")
	}
	return raw, nil
}

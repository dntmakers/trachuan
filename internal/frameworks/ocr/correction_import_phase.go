package ocr

import "errors"

type correctionImportPhaseError struct {
	phase string
	err   error
}

func (e *correctionImportPhaseError) Error() string { return e.err.Error() }
func (e *correctionImportPhaseError) Unwrap() error { return e.err }

func correctionImportPhase(phase string, err error) error {
	if err == nil {
		return nil
	}
	var existing *correctionImportPhaseError
	if errors.As(err, &existing) {
		return err
	}
	return &correctionImportPhaseError{phase: phase, err: err}
}

func CorrectionImportPhase(err error) string {
	var phased *correctionImportPhaseError
	if errors.As(err, &phased) {
		return phased.phase
	}
	return "import"
}

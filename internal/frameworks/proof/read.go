//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"os"
)

func ReadRecord(ctx context.Context, work, id, stage string, fields []string, roots RootsFunc, limit int64) (Record, []byte, error) {
	if !validID(id) || !validStage(stage) {
		return Record{}, nil, fail(CodeInternal, errors.New("invalid record identity"))
	}
	raw, _, err := ReadBounded(work, stagePrefix(id, stage)+"manifest.json", limit)
	if errors.Is(err, errTooLarge) {
		return Record{}, nil, fail(CodeInputChanged, err)
	}
	if err != nil {
		return Record{}, nil, err
	}
	r, err := DecodeRecord(raw, id, stage, fields, roots)
	if err != nil {
		return Record{}, nil, err
	}
	if err = checkStageEntries(work, r); err != nil {
		return Record{}, nil, err
	}
	for key, expected := range r.Outputs {
		if err = VerifyMember(ctx, work, key, expected); err != nil {
			return Record{}, nil, err
		}
	}
	return r, raw, nil
}

func checkStageEntries(work string, r Record) error {
	dir, err := openPrivateDir(work, "proof", r.ID, r.Stage)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(dir), "proof stage")
	defer func() { _ = file.Close() }()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return fail(CodeIO, err)
	}
	prefix := stagePrefix(r.ID, r.Stage)
	found := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return fail(CodeUnsafePath, errors.New("unexpected stage entry"))
		}
		if entry.Name() == "manifest.json" {
			continue
		}
		if _, ok := r.Outputs[prefix+entry.Name()]; !ok {
			return fail(CodeInputChanged, errors.New("unrecorded stage member"))
		}
		found++
	}
	if found != len(r.Outputs) {
		return fail(CodeInputChanged, errors.New("missing stage member"))
	}
	return nil
}

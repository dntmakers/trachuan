//go:build frameworksproof

package proof

import (
	"context"
	"errors"

	"danny.vn/trachuan/internal/frameworks/build"
)

type VerifiedRecord struct {
	work           string
	locks          *Locks
	Record         Record
	Raw            []byte
	ManifestMember Member
}

func ReadRecord(ctx context.Context, locks *Locks, id, stage string, fields []string, roots RootsFunc, limit int64) (*VerifiedRecord, error) {
	if !validID(id) || !validStage(stage) {
		return nil, fail(CodeInternal, errors.New("invalid record identity"))
	}
	if !locks.holdsProof(id) {
		return nil, fail(CodeLocked, errors.New("proof lock is not held"))
	}
	checked, err := build.ProofWorkDir(locks.work)
	if err != nil {
		return nil, err
	}
	raw, manifestMember, err := ReadBounded(checked, stagePrefix(id, stage)+"manifest.json", limit)
	if errors.Is(err, errTooLarge) {
		return nil, fail(CodeInputChanged, err)
	}
	if err != nil {
		return nil, err
	}
	if err = locks.verifyCommitted(checked, id, stage, raw); err != nil {
		return nil, err
	}
	r, err := DecodeRecord(raw, id, stage, fields, roots)
	if err != nil {
		return nil, err
	}
	if err = checkStageEntries(checked, r); err != nil {
		return nil, err
	}
	for key, expected := range r.Inputs {
		if err = VerifyMember(ctx, checked, key, expected); err != nil {
			return nil, drift(err)
		}
	}
	for key, expected := range r.Outputs {
		if err = VerifyMember(ctx, checked, key, expected); err != nil {
			return nil, drift(err)
		}
	}
	return &VerifiedRecord{work: checked, locks: locks, Record: r, Raw: raw, ManifestMember: manifestMember}, nil
}

func (v *VerifiedRecord) ReadInput(key string, limit int64) ([]byte, error) {
	if !v.locks.holdsProof(v.Record.ID) {
		return nil, fail(CodeLocked, errors.New("proof lock is not held"))
	}
	expected, ok := v.Record.Inputs[key]
	if !ok {
		return nil, fail(CodeUnsafePath, errors.New("undeclared input member"))
	}
	data, err := ReadMember(v.work, key, expected, limit)
	if errors.Is(err, errTooLarge) {
		return nil, fail(CodeInputChanged, err)
	}
	return data, drift(err)
}

func (v *VerifiedRecord) ReadOutput(key string, limit int64) ([]byte, error) {
	if !v.locks.holdsProof(v.Record.ID) {
		return nil, fail(CodeLocked, errors.New("proof lock is not held"))
	}
	expected, ok := v.Record.Outputs[key]
	if !ok {
		return nil, fail(CodeUnsafePath, errors.New("undeclared output member"))
	}
	data, err := ReadMember(v.work, key, expected, limit)
	if errors.Is(err, errTooLarge) {
		return nil, fail(CodeInputChanged, err)
	}
	return data, drift(err)
}

func (v *VerifiedRecord) OpenInput(key string) (*MemberReader, error) {
	if !v.locks.holdsProof(v.Record.ID) {
		return nil, fail(CodeLocked, errors.New("proof lock is not held"))
	}
	expected, ok := v.Record.Inputs[key]
	if !ok {
		return nil, fail(CodeUnsafePath, errors.New("undeclared input member"))
	}
	reader, err := openLockedMember(v.work, key, expected, v.locks, v.Record.ID)
	return reader, drift(err)
}

func (v *VerifiedRecord) OpenOutput(key string) (*MemberReader, error) {
	if !v.locks.holdsProof(v.Record.ID) {
		return nil, fail(CodeLocked, errors.New("proof lock is not held"))
	}
	expected, ok := v.Record.Outputs[key]
	if !ok {
		return nil, fail(CodeUnsafePath, errors.New("undeclared output member"))
	}
	reader, err := openLockedMember(v.work, key, expected, v.locks, v.Record.ID)
	return reader, drift(err)
}

func checkStageEntries(work string, r Record) error {
	dir, err := openCheckedDir(work, "proof", r.ID, r.Stage)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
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

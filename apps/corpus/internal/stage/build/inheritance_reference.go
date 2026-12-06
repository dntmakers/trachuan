package build

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

type inheritanceReference struct {
	fsys            fs.FS
	name            string
	loaded, present bool
	data            []byte
	sha256          string
	labels          taxonomy.FrozenLabels
}

func (input TaxonomyInput) WithInheritanceReference(fsys fs.FS, name string) (TaxonomyInput, error) {
	reference := inheritanceReference{fsys: fsys, name: name, loaded: true}
	data, err := fs.ReadFile(fsys, name)
	if errors.Is(err, fs.ErrNotExist) {
		input.inheritance = reference
		return input, nil
	}
	if err != nil {
		return TaxonomyInput{}, fmt.Errorf("read taxonomy inheritance reference: %w", err)
	}
	if reference.labels, err = taxonomy.ReadInheritanceReference(data); err != nil {
		return TaxonomyInput{}, err
	}
	reference.present, reference.data, reference.sha256 = true, data, hashBytes(data)
	input.inheritance = reference
	return input, nil
}

func (input TaxonomyInput) InheritanceReferenceSHA256() string { return input.inheritance.sha256 }

func (r inheritanceReference) pinned() error {
	if !r.loaded {
		return nil
	}
	data, err := fs.ReadFile(r.fsys, r.name)
	if errors.Is(err, fs.ErrNotExist) {
		if r.present {
			return fmt.Errorf("taxonomy inheritance reference bytes changed")
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read taxonomy inheritance reference: %w", err)
	}
	if !r.present || !bytes.Equal(data, r.data) {
		return fmt.Errorf("taxonomy inheritance reference bytes changed")
	}
	return nil
}

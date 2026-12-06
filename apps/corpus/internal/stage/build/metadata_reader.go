package build

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
)

type buildMetadataReader struct {
	ctx           context.Context
	dir, manifest string
	verified      bool
}

func (r buildMetadataReader) read(name string, required bool) ([]byte, bool, error) {
	if !r.verified {
		data, err := os.ReadFile(filepath.Join(r.dir, name))
		if !required && errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		return data, true, nil
	}
	var limit int64
	switch name {
	case "build.json":
		limit = 16 << 20
	case "inputs.json", "heading-exclusions.json", "heading-scan.json", "validity-review.json", "provenance.json", "calibration.json":
		limit = 256 << 20
	case reportsFileName:
		limit = 8 << 20
	default:
		return nil, false, fmt.Errorf("unsupported build metadata %s", name)
	}
	present, _, data, err := artifact.ReadVerifiedMemberBounded(r.ctx, r.dir, name, r.manifest, 1<<20, limit)
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}
	if required && !present {
		return nil, false, fmt.Errorf("manifest missing %s", name)
	}
	return data, present, nil
}

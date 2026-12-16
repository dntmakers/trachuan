package eval

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func (s *Stage) stagePrevious(env stage.Env, run stage.Run, db build.Database) ([]byte, error) {
	decision := run.Snapshot.PreviousReport
	if run.Snapshot.GapPolicy != nil && decision == nil {
		return nil, fmt.Errorf("verified predecessor decision missing")
	}
	if decision == nil {
		if s.cfg.Previous == "" {
			return nil, nil
		}
		return os.ReadFile(s.cfg.Previous)
	}
	if decision.None() {
		return nil, nil
	}
	if run.Snapshot.GapPolicy != nil {
		if len(db.PreviousReport) == 0 || len(db.PreviousReport) > releasechange.ReportSizeLimit || fmt.Sprintf("%x", sha256.Sum256(db.PreviousReport)) != decision.SHA256 {
			return nil, fmt.Errorf("verified predecessor report differs from the run's decision")
		}
		return append([]byte(nil), db.PreviousReport...), nil
	}
	path := filepath.Join(env.Artifacts.Abs(decision.Path), stage.PreviousReportFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read frozen previous report: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != decision.SHA256 {
		return nil, fmt.Errorf("frozen previous report SHA-256 differs from the run's decision")
	}
	return data, nil
}

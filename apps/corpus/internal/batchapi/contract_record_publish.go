package batchapi

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (r Recorder) publish(ctx context.Context, res *RecordResult, state recordState, auth *releaseverify.WorkshopAuthorization, session recordSession) error {
	roots := []struct{ path, label string }{{r.Roots.OCR, "OCR store marker"}, {r.Roots.Submissions, "submissions store marker"}}
	for _, root := range roots {
		if err := createStoreRoot(root.path, r.sync()); err != nil {
			return err
		}
		if err := removeMarkerStaging(root.path, r.sync()); err != nil {
			return err
		}
	}
	published, err := r.retained().publish(auth)
	if err != nil {
		return err
	}
	if published {
		res.Published = append(res.Published, "retained authorization")
	}
	if err = r.step("retained"); err != nil {
		return err
	}
	staged := make([]stagedMarker, len(roots))
	defer func() {
		for _, s := range staged {
			s.close()
		}
	}()
	for i, root := range roots {
		if state.markers[i] {
			continue
		}
		if staged[i], err = stageStoreMarker(root.path, auth.Baseline, r.sync()); err != nil {
			return err
		}
	}
	if err = r.step("staged"); err != nil {
		return err
	}
	if err = session.alive(ctx); err != nil {
		return err
	}
	written := 0
	for i, root := range roots {
		if staged[i].dir == nil {
			continue
		}
		if err = staged[i].install(auth.Baseline, r.Roots.CheckPrivateFile); err != nil {
			return err
		}
		res.Published = append(res.Published, root.label)
		if written++; written == 1 {
			if err = r.step("marker"); err != nil {
				return err
			}
		}
	}
	return r.step("markers")
}

func (r Recorder) recordGate(ctx context.Context, conn *pgx.Conn, auth *releaseverify.WorkshopAuthorization) (Gate, bool, error) {
	timeout := r.LockTimeout
	if timeout <= 0 {
		timeout = defaultRecordLockTimeout
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return Gate{}, false, fmt.Errorf("begin the gate record: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, strconv.FormatInt(max(timeout.Milliseconds(), 1), 10)+"ms"); err != nil {
		return Gate{}, false, fmt.Errorf("set the gate lock timeout: %w", err)
	}
	if _, err = tx.Exec(ctx, `LOCK TABLE public.batch_response_contract IN EXCLUSIVE MODE`); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
			return Gate{}, false, contractError(CodeWorkshopBusy, "guarded writers held the gate table past the lock timeout")
		}
		return Gate{}, false, fmt.Errorf("lock the gate: %w", err)
	}
	var setting string
	if err = tx.QueryRow(ctx, `SELECT coalesce(current_setting($1, true), '')`, contractSetting).Scan(&setting); err != nil {
		return Gate{}, false, fmt.Errorf("read the batch response setting: %w", err)
	}
	if setting != "" {
		return Gate{}, false, contractError(CodeGuardMissing, "the contract setting is already set")
	}
	gate, err := readGate(ctx, tx)
	switch {
	case err != nil:
		return Gate{}, false, err
	case gate != nil && !compatibleGate(gate, auth):
		return Gate{}, false, contractError(CodeGateConflict, "the recorded gate is not compatible with this authorization")
	case gate != nil:
		return *gate, false, nil
	}
	if _, err = tx.Exec(ctx, `SELECT set_config($1, '2', true)`, contractSetting); err != nil {
		return Gate{}, false, fmt.Errorf("select the batch response contract: %w", err)
	}
	var g Gate
	err = tx.QueryRow(ctx, `INSERT INTO public.batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, $1, $2, $3, $4, now()) RETURNING format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at`, auth.Baseline, auth.Sequence, auth.Commit, auth.ManifestSHA256).Scan(&g.FormatVersion, &g.ReaderBaselineSequence, &g.EnablingReleaseSequence, &g.EnablingCommit, &g.AuthorizationSHA256, &g.RecordedAt)
	if err != nil {
		return Gate{}, false, fmt.Errorf("record the gate: %w", err)
	}
	if err = r.step("inserted"); err != nil {
		return Gate{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Gate{}, false, fmt.Errorf("commit the gate: %w", err)
	}
	return g, true, nil
}

func (r Recorder) Notice(ctx context.Context) string {
	markers := false
	for _, root := range []string{r.Roots.OCR, r.Roots.Submissions} {
		if marker, _ := ReadStoreMarker(root, r.Roots.CheckPrivateFile); marker.Exists {
			markers = true
		}
	}
	if !markers || r.Connect == nil {
		return ""
	}
	conn, err := r.Connect(ctx)
	if err != nil {
		return NoticeGateUnknown
	}
	defer func() { _ = conn.Close(ctx) }()
	gate, err := readGate(ctx, conn)
	switch {
	case err != nil:
		return NoticeGateUnknown
	case gate == nil:
		return NoticeMarkersWithoutGate
	}
	return ""
}

func createStoreRoot(path string, sync func(*os.File) error) error {
	err := os.Mkdir(path, 0700)
	if errors.Is(err, fs.ErrNotExist) {
		parent := filepath.Dir(path)
		if parent == path {
			return fmt.Errorf("create store root: %w", err)
		}
		if err = createStoreRoot(parent, sync); err != nil {
			return err
		}
		err = os.Mkdir(path, 0700)
	}
	switch {
	case errors.Is(err, fs.ErrExist):
	case err != nil:
		return fmt.Errorf("create store root: %w", err)
	default:
		if err = syncDirectory(filepath.Dir(path), sync); err != nil {
			return err
		}
	}
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open store root: %w", err)
	}
	info, err := dir.Stat()
	_ = dir.Close()
	if err != nil || !info.IsDir() {
		return contractError(CodeGuardMissing, "a store root is not a directory")
	}
	return nil
}

func syncDirectory(path string, sync func(*os.File) error) error {
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open store root parent: %w", err)
	}
	if err = errors.Join(sync(dir), dir.Close()); err != nil {
		return fmt.Errorf("sync store root parent: %w", err)
	}
	return nil
}

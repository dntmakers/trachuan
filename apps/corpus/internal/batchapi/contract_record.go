package batchapi

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime/debug"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

const (
	CodeGateConflict          = "gate_conflict"
	CodeBinaryIdentity        = "binary_identity"
	CodeRetentionFailed       = "retention_failed"
	CodeAuthorizationConflict = "authorization_conflict"
	CodeScanUnclean           = "scan_unclean"

	NoticeMarkersWithoutGate = "store markers exist without a gate: every guarded command refuses until this command completes; run it again"
	NoticeGateUnknown        = "store markers exist and the gate could not be read: if a guarded command stops with batch response gate_missing, run this command again"

	defaultRecordLockTimeout = 10 * time.Second
)

type AuthorizationVerifier func(ctx context.Context, manifest, bundle, hostBundle []byte) (*releaseverify.WorkshopAuthorization, error)

type Recorder struct {
	Roots         StoreRoots
	Home          string
	Verify        AuthorizationVerifier
	BuildInfo     func() (*debug.BuildInfo, bool)
	Connect       func(context.Context) (*pgx.Conn, error)
	LockOCRStore  func() (func(), error)
	Scan          func(context.Context) ([]string, error)
	LockTimeout   time.Duration
	retention     retentionChecks
	syncDirectory func(*os.File) error
	fault         func(string) error
}

type RecordResult struct {
	Gate         Gate
	Recorded     bool
	Published    []string
	ScanFindings []string
	Notice       string
}

type recordState struct {
	gate    *Gate
	markers [2]bool
}

func (s recordState) firstEnabling() bool { return s.gate == nil && !s.markers[0] && !s.markers[1] }

type recordSession struct {
	conn *pgx.Conn
	pid  int32
}

func (r Recorder) Record(ctx context.Context, files AuthorizationFiles) (res RecordResult, err error) {
	if r.Verify == nil || r.BuildInfo == nil || r.Connect == nil || r.LockOCRStore == nil || r.Scan == nil || r.Home == "" {
		return res, errors.New("the batch contract recorder is not configured")
	}
	defer func() {
		if err != nil {
			res.Notice = r.Notice(context.WithoutCancel(ctx))
			err = redact(err, pathLabel{r.Roots.OCR, "the OCR store"}, pathLabel{r.Roots.Submissions, "the submissions store"}, pathLabel{r.Home, "the account home"})
		}
	}()
	auth, err := r.verifyOne(ctx, files)
	if err != nil {
		return res, err
	}
	verified, err := r.checkSiblings(ctx, auth, files, nil)
	if err != nil {
		return res, err
	}
	info, ok := r.BuildInfo()
	if err = CheckBuildIdentity(info, ok, auth.Commit); err != nil {
		return res, err
	}
	conn, err := r.Connect(ctx)
	if err != nil {
		return res, fmt.Errorf("connect to the workshop database: %w", err)
	}
	session := recordSession{conn: conn}
	defer func() { err = errors.Join(err, session.close(ctx)) }()
	if err = checkGuardCatalog(ctx, conn); err != nil {
		return res, err
	}
	if _, err = r.inspect(ctx, conn, auth); err != nil {
		return res, err
	}
	if err = r.step("inspected"); err != nil {
		return res, err
	}
	unlockStore, err := r.lockStore()
	if err != nil {
		return res, err
	}
	defer unlockStore()
	if err = session.lock(ctx); err != nil {
		return res, err
	}
	if err = r.step("locked"); err != nil {
		return res, err
	}
	state, err := r.inspect(ctx, conn, auth)
	if err != nil {
		return res, err
	}
	if _, err = r.checkSiblings(ctx, auth, files, verified); err != nil {
		return res, err
	}
	if state.firstEnabling() {
		if res.ScanFindings, err = r.Scan(ctx); err != nil {
			return res, scanError(err)
		}
		if len(res.ScanFindings) > 0 {
			return res, contractError(CodeScanUnclean, fmt.Sprintf("the pre-enable scan found %d items that would stop a format-2 run", len(res.ScanFindings)))
		}
		if err = r.step("scanned"); err != nil {
			return res, err
		}
	}
	if err = session.alive(ctx); err != nil {
		return res, err
	}
	if err = r.publish(ctx, &res, state, auth, session); err != nil {
		return res, err
	}
	gate, recorded, err := r.recordGate(ctx, conn, auth)
	if err != nil {
		return res, err
	}
	res.Gate, res.Recorded = gate, recorded
	return res, r.step("committed")
}

func scanError(err error) error {
	var contract *ContractError
	if errors.As(err, &contract) {
		return err
	}
	return fmt.Errorf("run the pre-enable scan: %w", err)
}

func (r Recorder) retained() retainedStore { return retainedStore{home: r.Home, checks: r.retention} }

func (r Recorder) sync() func(*os.File) error {
	if r.syncDirectory != nil {
		return r.syncDirectory
	}
	return syncFile
}

func (r Recorder) checkSiblings(ctx context.Context, auth *releaseverify.WorkshopAuthorization, files AuthorizationFiles, verified map[string]AuthorizationFiles) (map[string]AuthorizationFiles, error) {
	siblings, err := r.retained().siblings()
	if err != nil {
		return nil, err
	}
	seen := map[string]AuthorizationFiles{}
	for _, sibling := range siblings {
		seen[sibling.name] = sibling.files
		if sibling.name == auth.ManifestSHA256 {
			if !sibling.files.equal(files) {
				return nil, contractError(CodeRetentionFailed, "retained authorization "+sibling.name+" holds other bytes")
			}
			continue
		}
		if earlier, ok := verified[sibling.name]; ok && earlier.equal(sibling.files) {
			continue
		}
		other, verifyErr := r.Verify(ctx, sibling.files.Manifest, sibling.files.Bundle, sibling.files.HostBundle)
		switch {
		case verifyErr != nil || other == nil:
			return nil, contractError(releaseverify.AuthorizationUnverified, fmt.Sprintf("retained authorization %s does not verify: %v", sibling.name, verifyErr))
		case other.ManifestSHA256 != sibling.name:
			return nil, contractError(releaseverify.AuthorizationUnverified, "retained authorization "+sibling.name+" is stored under another name")
		case other.Baseline != auth.Baseline:
			return nil, contractError(CodeAuthorizationConflict, fmt.Sprintf("retained authorization %s names baseline %d, this one %d", sibling.name, other.Baseline, auth.Baseline))
		}
	}
	return seen, nil
}

func (r Recorder) verifyOne(ctx context.Context, files AuthorizationFiles) (*releaseverify.WorkshopAuthorization, error) {
	auth, err := r.Verify(ctx, files.Manifest, files.Bundle, files.HostBundle)
	var refusal *releaseverify.AuthorizationError
	switch {
	case errors.As(err, &refusal):
		return nil, fmt.Errorf("%w: %v", &ContractError{Code: refusal.Code}, refusal.Err)
	case err != nil:
		return nil, contractCause(releaseverify.AuthorizationUnverified, "verify the authorization", err)
	case auth == nil:
		return nil, contractError(releaseverify.AuthorizationUnverified, "the verifier returned no authorization")
	}
	return auth, nil
}

func (r Recorder) inspect(ctx context.Context, conn *pgx.Conn, auth *releaseverify.WorkshopAuthorization) (recordState, error) {
	gate, err := readGate(ctx, conn)
	if err != nil {
		return recordState{}, err
	}
	if gate != nil && !compatibleGate(gate, auth) {
		return recordState{}, contractError(CodeGateConflict, "the recorded gate is not compatible with this authorization")
	}
	state := recordState{gate: gate}
	for i, root := range []string{r.Roots.OCR, r.Roots.Submissions} {
		marker, readErr := ReadStoreMarker(root, r.Roots.CheckPrivateFile)
		if readErr != nil {
			return recordState{}, readErr
		}
		if marker.Exists && marker.Baseline != auth.Baseline {
			return recordState{}, contractError(CodeGateConflict, "a store marker names another baseline")
		}
		state.markers[i] = marker.Exists
	}
	return state, nil
}

func compatibleGate(g *Gate, auth *releaseverify.WorkshopAuthorization) bool {
	if g.FormatVersion != 2 || g.ReaderBaselineSequence != auth.Baseline {
		return false
	}
	return g.AuthorizationSHA256 != auth.ManifestSHA256 || (g.EnablingReleaseSequence == auth.Sequence && g.EnablingCommit == auth.Commit)
}

func (r Recorder) lockStore() (func(), error) {
	unlock, err := r.LockOCRStore()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return func() {}, nil
	case errors.Is(err, unix.EWOULDBLOCK):
		return nil, contractError(CodeWorkshopBusy, "an OCR check holds check.lock")
	case err != nil:
		return nil, fmt.Errorf("take check.lock: %w", err)
	}
	return unlock, nil
}

func (s *recordSession) lock(ctx context.Context) error {
	var taken bool
	if err := s.conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1), pg_backend_pid()`, invocationLockKey).Scan(&taken, &s.pid); err != nil {
		return fmt.Errorf("take the invocation lock: %w", err)
	}
	if !taken {
		s.pid = 0
		return contractError(CodeWorkshopBusy, "a guarded command holds the invocation lock")
	}
	return nil
}

func (s recordSession) alive(ctx context.Context) error {
	var pid int32
	if err := s.conn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil || pid != s.pid {
		return contractError(CodeLockLost, "the session holding the invocation lock ended")
	}
	return nil
}

func (s recordSession) close(ctx context.Context) error {
	if s.pid != 0 {
		return ReleaseSessionLock(ctx, s.conn, `SELECT pg_advisory_unlock($1)`, invocationLockKey, "invocation lock")
	}
	_ = s.conn.Close(context.WithoutCancel(ctx))
	return nil
}

func (r Recorder) step(name string) error {
	if r.fault == nil {
		return nil
	}
	return r.fault(name)
}

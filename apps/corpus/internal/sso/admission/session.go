package admission

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Config struct {
	RPS         int
	Concurrency int
	Profile     string
}

type Session struct {
	mu         sync.Mutex
	cond       *sync.Cond
	dir        string
	lock       *os.File
	state      state
	cfg        Config
	gate       *Gate
	takeover   time.Time
	crashed    bool
	active     int
	closing    bool
	failed     error
	closed     bool
	current    atomic.Pointer[Gate]
	persisted  state
	dirInfo    os.FileInfo
	lockInfo   os.FileInfo
	markerInfo os.FileInfo
}

func Open(dir string, cfg Config) (*Session, error) {
	if err := CheckLegacy(dir); err != nil {
		return nil, err
	}
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve directory: %w", err)
	}
	if cfg.Profile == "" || len(cfg.Profile) > 128 {
		return nil, errors.New("profile is required")
	}
	g, err := newGate(cfg.RPS, cfg.Concurrency)
	if err != nil {
		return nil, err
	}
	f, err := openPrivate(filepath.Join(dir, "sso.lock"), syscall.O_RDWR)
	if err != nil {
		return nil, err
	}
	if lockErr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); lockErr != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock session: %w", lockErr)
	}
	value, err := readState(dir)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	now := time.Now()
	if now.UTC().Before(value.HighWater) {
		_ = f.Close()
		return nil, ErrClock
	}
	if value.RPS != 0 && (cfg.RPS > value.RPS || cfg.Concurrency > value.Concurrency) {
		_ = f.Close()
		return nil, errors.New("profile exceeds prior limits")
	}
	if value.Profile != "" && cfg.Profile != value.Profile {
		_ = f.Close()
		return nil, errors.New("profile transition requires approval")
	}
	markerInfo, markerExists, err := acquireMarker(dir)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	s := &Session{dir: dir, lock: f, state: value, cfg: cfg, gate: g, takeover: now, crashed: value.Open || markerExists, markerInfo: markerInfo}
	s.cond = sync.NewCond(&s.mu)
	s.current.Store(g)
	s.dirInfo, err = os.Stat(dir)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	s.lockInfo, err = f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	s.persisted = value
	if err := s.verifyLocked(); err != nil {
		_ = f.Close()
		return nil, err
	}
	if s.crashed || value.Paused {
		g.cancel(ErrPaused)
	}
	interval := g.interval
	if value.RPS > 0 {
		oldInterval := (time.Second + time.Duration(value.RPS) - 1) / time.Duration(value.RPS)
		if oldInterval > interval {
			interval = oldInterval
		}
	}
	g.next = now.Add(interval)
	if value.RetryAfter.After(g.next) {
		g.next = value.RetryAfter
	}
	if value.NotBefore.After(g.next) {
		g.next = value.NotBefore
	}
	value.Open = true
	value.HighWater = now.UTC()
	value.RPS, value.Concurrency, value.Profile = cfg.RPS, cfg.Concurrency, cfg.Profile
	s.state = value
	if err := writeState(dir, value); err != nil {
		_ = f.Close()
		return nil, err
	}
	s.persisted = value
	return s, nil
}

func (s *Session) gateError() error { return context.Cause(s.gate.ctx) }

func (s *Session) verifyLocked() error {
	if err := privateDir(s.dir); err != nil {
		return err
	}
	dir, err := os.Stat(s.dir)
	if err != nil || !os.SameFile(dir, s.dirInfo) {
		return errors.New("state directory changed")
	}
	lockFile, err := openPrivate(filepath.Join(s.dir, "sso.lock"), syscall.O_RDONLY)
	if err != nil {
		return err
	}
	lock, statErr := lockFile.Stat()
	closeErr := lockFile.Close()
	if statErr != nil || closeErr != nil || !os.SameFile(lock, s.lockInfo) {
		return errors.New("session lock changed")
	}
	marker, err := openPrivate(filepath.Join(s.dir, "sso-open"), syscall.O_RDONLY)
	if err != nil {
		return err
	}
	markerInfo, markerErr := marker.Stat()
	markerCloseErr := marker.Close()
	if markerErr != nil || markerCloseErr != nil || markerInfo.Size() != 0 || !os.SameFile(markerInfo, s.markerInfo) {
		return errors.New("session marker changed")
	}
	current, err := readState(s.dir)
	if err != nil {
		return err
	}
	if current != s.persisted {
		return errors.New("session state changed externally")
	}
	return nil
}

func (s *Session) persistLocked() error {
	if err := s.verifyLocked(); err != nil {
		s.failed = err
		s.gate.cancel(err)
		return err
	}
	clockNow := time.Now()
	wallElapsed := clockNow.Round(0).Sub(s.takeover.Round(0))
	monoElapsed := clockNow.Sub(s.takeover)
	now := clockNow.UTC()
	if !s.gate.hasMonotonic(clockNow) || !s.gate.hasMonotonic(s.takeover) || clockNow.Before(s.takeover) || wallElapsed-monoElapsed > time.Second || monoElapsed-wallElapsed > time.Second || now.Before(s.state.HighWater) {
		s.failed = ErrClock
		s.gate.cancel(ErrClock)
		return ErrClock
	}
	s.state.HighWater = now
	if err := writeState(s.dir, s.state); err != nil {
		s.failed = err
		s.gate.cancel(err)
		return err
	}
	s.persisted = s.state
	return nil
}

func (s *Session) Pause() error {
	s.current.Load().stop(ErrPaused)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("session closed")
	}
	g := s.gate
	g.cancel(ErrPaused)
	s.state.Paused = true
	err := s.persistLocked()
	s.mu.Unlock()
	g.stop(ErrPaused)
	return err
}

func (s *Session) SetProfile(cfg Config, approved bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !approved || (!s.state.Paused && !s.crashed) || s.active != 0 || s.closing || s.failed != nil {
		return errors.New("profile transition requires an approved, reconciled, paused session")
	}
	if cfg.Profile == "" || len(cfg.Profile) > 128 || cfg.Profile == s.cfg.Profile {
		return errors.New("new profile identity required")
	}
	if s.crashed && (cfg.Concurrency != 1 || cfg.RPS > s.cfg.RPS) {
		return errors.New("crash recovery requires a serial profile without a rate increase")
	}
	g, err := newGate(cfg.RPS, cfg.Concurrency)
	if err != nil {
		return err
	}
	interval := g.interval
	if s.gate.interval > interval {
		interval = s.gate.interval
	}
	if until := time.Now().Add(interval); until.After(s.state.NotBefore) {
		s.state.NotBefore = until.UTC()
	}
	s.state.RPS, s.state.Concurrency, s.state.Profile = cfg.RPS, cfg.Concurrency, cfg.Profile
	if s.crashed {
		s.state.Paused = true
	}
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.cfg = cfg
	return nil
}

func (s *Session) Resume(reconciled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !reconciled || s.active != 0 || s.closing || s.failed != nil {
		return errors.New("session cannot resume before reconciliation and drain")
	}
	if s.crashed && s.cfg.Concurrency != 1 {
		return errors.New("crash recovery requires serial control")
	}
	g, err := newGate(s.cfg.RPS, s.cfg.Concurrency)
	if err != nil {
		return err
	}
	g.next = time.Now().Add(g.interval)
	if s.crashed {
		interval := g.interval
		if s.gate.interval > interval {
			interval = s.gate.interval
		}
		recovery := s.takeover.Add(30*time.Second + interval)
		if recovery.After(g.next) {
			g.next = recovery
		}
	}
	if s.state.RetryAfter.After(g.next) {
		g.next = s.state.RetryAfter
	}
	if s.state.NotBefore.After(g.next) {
		g.next = s.state.NotBefore
	}
	s.state.NotBefore = g.next.UTC()
	s.state.Paused = false
	s.state.RetryAfterReview = false
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.gate = g
	s.current.Store(g)
	s.crashed = false
	return nil
}

func (s *Session) Track() (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.failed != nil {
		return nil, errors.New("session closed or failed")
	}
	s.active++
	var once sync.Once
	return func() { once.Do(func() { s.mu.Lock(); s.active--; s.cond.Broadcast(); s.mu.Unlock() }) }, nil
}

func (s *Session) Do(ctx context.Context, permission func(context.Context) error, reserve func(context.Context, time.Time) error, transfer func(context.Context) (Outcome, error)) error {
	s.mu.Lock()
	if s.closing || s.failed != nil {
		s.mu.Unlock()
		return errors.New("session closed or failed")
	}
	g := s.gate
	s.active++
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.active--; s.cond.Broadcast(); s.mu.Unlock() }()
	if transfer == nil || reserve == nil || permission == nil {
		return g.Do(ctx, permission, reserve, transfer)
	}
	checkedReserve := func(ctx context.Context, at time.Time) error {
		if err := reserve(ctx, at); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.verifyLocked(); err != nil {
			s.failed = err
			g.cancel(err)
			return err
		}
		return nil
	}
	err := g.Do(ctx, permission, checkedReserve, func(ctx context.Context) (Outcome, error) {
		out, err := transfer(ctx)
		if recordErr := s.record(out); recordErr != nil {
			return out, errors.Join(err, recordErr)
		}
		return out, err
	})
	if errors.Is(err, ErrClock) {
		s.mu.Lock()
		s.failed = ErrClock
		s.mu.Unlock()
	}
	return err
}

func (s *Session) Close() error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return errors.New("session already closing")
	}
	s.closing = true
	g := s.gate
	g.cancel(context.Canceled)
	s.mu.Unlock()
	g.stop(context.Canceled)
	s.mu.Lock()
	for s.active != 0 {
		s.cond.Wait()
	}
	var err error
	if s.failed == nil {
		if !s.crashed {
			s.state.Open = false
		}
		err = s.persistLocked()
	} else {
		err = s.failed
	}
	if err == nil && !s.crashed {
		if removeErr := os.Remove(filepath.Join(s.dir, "sso-open")); removeErr != nil {
			err = fmt.Errorf("remove session marker: %w", removeErr)
		} else {
			err = syncDir(s.dir)
		}
	}
	closeErr := s.lock.Close()
	s.closed = true
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return fmt.Errorf("close session lock: %w", closeErr)
	}
	return nil
}

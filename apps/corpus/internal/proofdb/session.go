//go:build frameworksproof

package proofdb

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

var ErrCleanup = errors.New("cleanup")
var ErrLocked = errors.New("locked")
var ErrBinding = errors.New("binding")

type Session struct {
	mu      sync.Mutex
	active  sync.WaitGroup
	journal *journal
	cfg     stagebuild.Config
	closed  bool
}

func localDatabase(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return false
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil {
		return false
	}
	hosts := []string{cfg.Host}
	for _, fallback := range cfg.Fallbacks {
		hosts = append(hosts, fallback.Host)
	}
	for _, host := range hosts {
		if host == "localhost" || filepath.IsAbs(host) {
			continue
		}
		ip, parseErr := netip.ParseAddr(host)
		if parseErr != nil || !ip.IsLoopback() {
			return false
		}
	}
	return true
}

func Acquire(ctx context.Context, work, proof string, cfg stagebuild.Config) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !localDatabase(cfg.BuilderURL) {
		return nil, ErrBinding
	}
	j, err := openJournal(work, proof)
	if err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		if errors.Is(err, releaseverify.ErrUnsafePath) {
			return nil, err
		}
		return nil, ErrCleanup
	}
	session := &Session{journal: j, cfg: cfg}
	if err = session.drain(ctx); err != nil {
		_ = j.close()
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		_ = j.close()
		return nil, err
	}
	return session, nil
}

func Drain(ctx context.Context, work, proof string, cfg stagebuild.Config) error {
	session, err := Acquire(ctx, work, proof, cfg)
	if err != nil {
		return err
	}
	return session.Close()
}

func (s *Session) drain(ctx context.Context) error {
	entries, err := s.journal.entries()
	if err != nil {
		return ErrCleanup
	}
	for _, entry := range entries {
		if err = stagebuild.DropTemporaryDatabase(ctx, s.cfg, entry.Name, entry.Marker, entry.Cluster); err != nil {
			return ErrCleanup
		}
		if err = s.journal.remove(entry); err != nil {
			return ErrCleanup
		}
	}
	return nil
}

func (s *Session) WithDatabase(ctx context.Context, rel, attempt string, use func(context.Context, *pgx.Conn, *Resources) error) (result error) {
	if use == nil {
		return ErrBinding
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrCleanup
	}
	if _, err := newEntry(s.journal.work, s.journal.proof, rel, attempt, 0); err != nil {
		s.mu.Unlock()
		return ErrBinding
	}
	slot, err := s.journal.nextSlot()
	if err != nil {
		s.mu.Unlock()
		return ErrCleanup
	}
	entry, err := newEntry(s.journal.work, s.journal.proof, rel, attempt, slot)
	if err != nil {
		s.mu.Unlock()
		return ErrBinding
	}
	entry.Cluster, err = stagebuild.DatabaseClusterID(ctx, s.cfg)
	if err != nil || !validCluster(entry.Cluster) {
		s.mu.Unlock()
		return ErrCleanup
	}
	if err = s.journal.record(entry); err != nil {
		s.mu.Unlock()
		return ErrCleanup
	}
	s.active.Add(1)
	s.mu.Unlock()
	defer s.active.Done()
	var created, closerFailed bool
	defer func() {
		if !created || closerFailed {
			result = errors.Join(result, ErrCleanup)
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if cleanupErr := stagebuild.DropTemporaryDatabase(cleanupCtx, s.cfg, entry.Name, entry.Marker, entry.Cluster); cleanupErr != nil {
			result = errors.Join(result, ErrCleanup)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if removeErr := s.journal.remove(entry); removeErr != nil {
			result = errors.Join(result, ErrCleanup)
		}
	}()
	created, result = stagebuild.CreateTemporaryDatabase(ctx, s.cfg, entry.Name, entry.Marker, entry.Cluster, func(ctx context.Context, conn *pgx.Conn) (result error) {
		var resources Resources
		defer func() {
			if err := resources.close(); err != nil {
				closerFailed = true
				result = errors.Join(result, ErrCleanup)
			}
		}()
		return use(ctx, conn, &resources)
	})
	return result
}

func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrCleanup
	}
	s.closed = true
	s.mu.Unlock()
	s.active.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.journal.entries()
	if err != nil || len(entries) != 0 {
		_ = s.journal.close()
		return ErrCleanup
	}
	if err = s.journal.close(); err != nil {
		return ErrCleanup
	}
	return nil
}

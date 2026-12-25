//go:build frameworksproof

package proofdb

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/builderurl"
	frameworkproof "danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

var ErrCleanup = frameworkproof.WithCode(frameworkproof.CodeCleanup, errors.New("cleanup"))
var ErrLocked = frameworkproof.WithCode(frameworkproof.CodeLocked, errors.New("locked"))
var ErrBinding = frameworkproof.WithCode(frameworkproof.CodeBinding, errors.New("binding"))

var (
	errClosedSession = frameworkproof.WithCode(frameworkproof.CodeInternal, errors.New("proof session closed"))
	errCluster       = frameworkproof.WithCode(frameworkproof.CodeRuntime, errors.New("proof database cluster unavailable"))
)

type Session struct {
	mu           sync.Mutex
	active       sync.WaitGroup
	journal      *journal
	cfg          stagebuild.Config
	closed       bool
	closerFailed bool
}

func localDatabase(raw string) bool {
	if strings.ContainsAny(raw, " #") || (!strings.HasPrefix(raw, "postgres://") && !strings.HasPrefix(raw, "postgresql://")) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || strings.Contains(u.Host, ",") {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for _, key := range []string{"hostaddr", "target_session_attrs", "service", "servicefile"} {
		if query.Has(key) {
			return false
		}
	}
	host, hostOK := singleSetting(query, "host", u.Hostname())
	port, portOK := singleSetting(query, "port", u.Port())
	if !hostOK || !portOK || host == "" || port == "" || strings.Contains(host, ",") {
		return false
	}
	cfg, err := builderurl.ConnConfig(raw)
	if err != nil || cfg.Host != host || strconv.Itoa(int(cfg.Port)) != port || cfg.ValidateConnect != nil || len(cfg.Fallbacks) > 1 {
		return false
	}
	if _, ok := cfg.RuntimeParams["hostaddr"]; ok {
		return false
	}
	for _, fallback := range cfg.Fallbacks {
		if fallback.Host != cfg.Host || fallback.Port != cfg.Port || (fallback.TLSConfig == nil) == (cfg.TLSConfig == nil) {
			return false
		}
	}
	if filepath.IsAbs(host) {
		return filepath.Clean(host) == host
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Zone() == "" && ip.IsLoopback()
}

func singleSetting(query url.Values, key, authority string) (string, bool) {
	values, ok := query[key]
	if !ok {
		return authority, true
	}
	return values[0], len(values) == 1 && authority == ""
}

func Acquire(ctx context.Context, work, proof string, cfg stagebuild.Config) (*Session, error) {
	return acquire(ctx, cfg, func() (*journal, error) { return openJournal(work, proof) })
}

func acquire(ctx context.Context, cfg stagebuild.Config, open func() (*journal, error)) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !localDatabase(cfg.BuilderURL) {
		return nil, ErrBinding
	}
	j, err := open()
	if err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		if errors.Is(err, releaseverify.ErrUnsafePath) || errors.Is(err, errHeldLock) {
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
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.closed {
		s.mu.Unlock()
		return errClosedSession
	}
	if _, err := newEntry(s.journal.work, s.journal.proof, rel, attempt, 0); err != nil {
		s.mu.Unlock()
		return ErrBinding
	}
	slot, err := s.journal.nextSlot()
	if err != nil {
		s.mu.Unlock()
		return frameworkproof.WithCode(frameworkproof.CodeIO, err)
	}
	entry, err := newEntry(s.journal.work, s.journal.proof, rel, attempt, slot)
	if err != nil {
		s.mu.Unlock()
		return ErrBinding
	}
	entry.Cluster, err = stagebuild.DatabaseClusterID(ctx, s.cfg)
	if err = clusterFailure(ctx, entry.Cluster, err); err != nil {
		s.mu.Unlock()
		return err
	}
	if err = s.journal.record(entry); err != nil {
		err = s.journal.recordFailure(slot, err)
		s.mu.Unlock()
		return err
	}
	s.active.Add(1)
	s.mu.Unlock()
	defer s.active.Done()
	var created, closerFailed, toolFailed bool
	defer func() {
		if toolFailed {
			result = errors.Join(result, ErrBinding)
		}
		if !created {
			result = errors.Join(result, ctx.Err())
		}
		if !created || closerFailed || toolFailed {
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
		created = true
		resources := Resources{cfg: s.cfg, entry: entry}
		defer func() {
			if err := resources.close(); err != nil {
				closerFailed = true
				s.mu.Lock()
				s.closerFailed = true
				s.mu.Unlock()
				result = errors.Join(result, ErrCleanup)
			}
			resources.mu.Lock()
			toolFailed = resources.toolFailed
			resources.mu.Unlock()
		}()
		return use(ctx, conn, &resources)
	})
	return result
}

func clusterFailure(ctx context.Context, id string, err error) error {
	if err == nil && validCluster(id) {
		return nil
	}
	if err == nil {
		return ErrBinding
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return errCluster
}

func (j *journal) recordFailure(slot uint32, err error) error {
	var st unix.Stat_t
	name := strconv.FormatUint(uint64(slot), 10) + ".json"
	if statErr := unix.Fstatat(int(j.dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(statErr, unix.ENOENT) {
		return ErrCleanup
	}
	return frameworkproof.WithCode(frameworkproof.CodeIO, err)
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
	if s.closerFailed {
		_ = s.journal.closeHoldingLock()
		return ErrCleanup
	}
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

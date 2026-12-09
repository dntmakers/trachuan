package ocrcheck

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

const workshopLockKey int64 = -9055374549603787947

func LockStore(root string, create bool) (func(), error) {
	flags := os.O_RDWR
	if create {
		if err := os.MkdirAll(root, 0700); err != nil {
			return nil, fmt.Errorf("create OCR store directory: %w", err)
		}
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(filepath.Join(root, "check.lock"), flags, 0600)
	if err != nil {
		return nil, fmt.Errorf("open OCR check lock: %w", err)
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another OCR check command holds this store: %w", err)
	}
	return func() { _ = f.Close() }, nil
}

type WorkshopLock struct {
	mu   sync.Mutex
	conn *pgx.Conn
	pid  int32
}

func (d *Database) LockWorkshop(ctx context.Context) (*WorkshopLock, error) {
	conn, err := pgx.ConnectConfig(ctx, d.pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, fmt.Errorf("open workshop OCR lock connection: %w", err)
	}
	l := &WorkshopLock{conn: conn}
	var taken bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1), pg_backend_pid()`, workshopLockKey).Scan(&taken, &l.pid); err != nil || !taken {
		closeLockConnection(conn)
		if err != nil {
			return nil, fmt.Errorf("take workshop OCR lock: %w", err)
		}
		return nil, fmt.Errorf("another OCR check holds the workshop")
	}
	return l, nil
}

func (l *WorkshopLock) Alive(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var pid int32
	if l.conn == nil || l.conn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid) != nil || pid != l.pid {
		return fmt.Errorf("the workshop OCR lock was lost")
	}
	return nil
}

func (l *WorkshopLock) Close(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return nil
	}
	conn := l.conn
	l.conn = nil
	return batchapi.ReleaseSessionLock(ctx, conn, `SELECT pg_advisory_unlock($1)`, workshopLockKey, "workshop OCR lock")
}

func (d *Database) Lock(ctx context.Context, checker string) (func(), error) {
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire OCR check lock connection: %w", err)
	}
	hash := sha256.Sum256([]byte("trachuan/ocr-check/lock/" + checker))
	key := int64(binary.BigEndian.Uint64(hash[:8]))
	var acquired bool
	err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&acquired)
	if err != nil {
		closeLockConnection(conn.Hijack())
		return nil, fmt.Errorf("acquire OCR check lock: %w", err)
	}
	if !acquired {
		conn.Release()
		return nil, fmt.Errorf("another OCR check for this checker is running")
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var released bool
		if err := conn.QueryRow(releaseCtx, "SELECT pg_advisory_unlock($1)", key).Scan(&released); err != nil || !released {
			closeLockConnection(conn.Hijack())
			return
		}
		conn.Release()
	}, nil
}

func closeLockConnection(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = conn.Close(ctx)
}

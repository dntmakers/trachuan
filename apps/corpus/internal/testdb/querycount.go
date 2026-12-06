//go:build integration

package testdb

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type QueryCounter struct {
	mu  sync.Mutex
	sql []string
}

func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	c.mu.Lock()
	c.sql = append(c.sql, data.SQL)
	c.mu.Unlock()
	return ctx
}

func (*QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *QueryCounter) Reset() {
	c.mu.Lock()
	c.sql = nil
	c.mu.Unlock()
}

func (c *QueryCounter) Count(fragment string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, statement := range c.sql {
		if strings.Contains(statement, fragment) {
			n++
		}
	}
	return n
}

func (c *QueryCounter) Total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sql)
}

func OpenCounted(t *testing.T) (*pgxpool.Pool, *QueryCounter) {
	t.Helper()
	counter := &QueryCounter{}
	cfg, err := pgxpool.ParseConfig(New(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Tracer = counter
	db, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db, counter
}

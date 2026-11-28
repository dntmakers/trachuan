//go:build integration

package publicsummary

import (
	"context"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgres_HandshakeTimeoutUsesStatementBudget(t *testing.T) {
	server := newStalledPostgres(t)
	guard := testwait.Context(t, context.Background())
	cfg, err := postgresConfig(server.URL()+"&connect_timeout=60", "corpus_vn_20990101")
	if err != nil || cfg.ConnectTimeout != 2*time.Second {
		t.Fatalf("connection budget: %v, %v", cfg, err)
	}
	result := make(chan error, 1)
	go func() {
		pool, err := OpenPostgres(server.URL()+"&connect_timeout=60")(context.Background(), "corpus_vn_20990101")
		if pool != nil {
			pool.Close()
		}
		result <- err
	}()
	if _, ok := receivePromptly(t, server.accepted, "handshake did not start"); !ok {
		server.Close()
		return
	}
	select {
	case err := <-result:
		if !pgconn.Timeout(err) {
			t.Fatalf("expected timeout, got %v", err)
		}
	case <-guard.Done():
		server.Close()
		t.Fatal("connection attempt did not finish")
	}
	receivePromptly(t, server.disconnected, "timed out attempt retained a socket")
}

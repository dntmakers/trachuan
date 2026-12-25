//go:build integration && frameworksproof

package proofdb

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func (f *databaseFixture) interceptConnections(t *testing.T, before func() error) {
	t.Helper()
	upstream, err := pgx.ParseConfig(f.cfg.BuilderURL)
	require.NoError(t, err)
	network, address := pgconn.NetworkAddress(upstream.Host, upstream.Port)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var wg sync.WaitGroup
	t.Cleanup(func() {
		_ = listener.Close()
		wg.Wait()
	})
	wg.Go(func() {
		for {
			client, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			wg.Go(func() {
				defer func() { _ = client.Close() }()
				if beforeErr := before(); beforeErr != nil {
					t.Error(beforeErr)
					return
				}
				server, dialErr := (&net.Dialer{}).DialContext(t.Context(), network, address)
				if dialErr != nil {
					t.Error(dialErr)
					return
				}
				wg.Go(func() {
					_, _ = io.Copy(server, client)
					_ = server.Close()
				})
				_, _ = io.Copy(client, server)
				_ = server.Close()
			})
		}
	})
	u, err := url.Parse(f.cfg.BuilderURL)
	require.NoError(t, err)
	query := u.Query()
	query.Del("host")
	query.Del("port")
	u.RawQuery = query.Encode()
	u.Host = listener.Addr().String()
	f.cfg.BuilderURL = u.String()
}

func requireRecordRefusal(t *testing.T, f databaseFixture, session *Session, code string) {
	t.Helper()
	called := false
	err := session.WithDatabase(t.Context(), f.release, f.attempt, func(context.Context, *pgx.Conn, *Resources) error {
		called = true
		return nil
	})
	require.Error(t, err)
	require.Equal(t, code, proof.Code(err))
	if code == proof.CodeCleanup {
		require.ErrorIs(t, err, ErrCleanup)
	}
	require.False(t, called)
	require.False(t, f.exists(t, fmt.Sprintf("frameworks_proof_%s_0", f.proof)))
}

func TestSession_WithDatabaseFailedRecordWithEntryIsCleanup(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	planted := filepath.Join(f.work, "proof", f.proof, "cleanup", "0.json")
	require.NoError(t, os.WriteFile(planted, []byte("{}\n"), 0600))
	requireRecordRefusal(t, f, session, proof.CodeCleanup)
	require.FileExists(t, planted)
	require.NoError(t, os.Remove(planted))
	require.NoError(t, session.Close())
}

func TestSession_WithDatabaseFailedRecordWithoutEntryIsIO(t *testing.T) {
	f := newDatabaseFixture(t)
	cleanup := filepath.Join(f.work, "proof", f.proof, "cleanup")
	f.interceptConnections(t, func() error { return os.Chmod(cleanup, 0500) })
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Chmod(cleanup, 0700) })
	requireRecordRefusal(t, f, session, proof.CodeIO)
	require.NoFileExists(t, filepath.Join(cleanup, "0.json"))
	require.NoError(t, os.Chmod(cleanup, 0700))
	require.NoError(t, session.Close())
}

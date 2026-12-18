//go:build integration && frameworksproof

package proofdb

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type crashInput struct {
	Phase      string `json:"phase"`
	Work       string `json:"work"`
	Proof      string `json:"proof"`
	Attempt    string `json:"attempt"`
	Release    string `json:"release"`
	BuilderURL string `json:"builder_url"`
	Template   string `json:"template"`
}

func TestSession_DrainsAfterProcessCrash(t *testing.T) {
	if os.Getenv("PROOFDB_TEST_CHILD") == "1" {
		var input crashInput
		if json.NewDecoder(os.Stdin).Decode(&input) != nil {
			t.Fatal("invalid child input")
		}
		cfg := stagebuild.Config{BuilderURL: input.BuilderURL, Template: input.Template}
		if input.Phase == "before-create" {
			journal, err := openJournal(input.Work, input.Proof)
			if err != nil {
				t.Fatal("open child journal")
			}
			slot, err := journal.nextSlot()
			if err != nil {
				t.Fatal("reserve child slot")
			}
			entry, err := newEntry(input.Work, input.Proof, input.Release, input.Attempt, slot)
			if err != nil {
				t.Fatal("create child identity")
			}
			entry.Cluster, err = stagebuild.DatabaseClusterID(t.Context(), cfg)
			if err != nil || journal.record(entry) != nil {
				t.Fatal("record child journal")
			}
			if _, err = fmt.Fprintln(os.Stdout, "ready"); err != nil {
				t.Fatal("signal child")
			}
			<-t.Context().Done()
			t.Fatal("child unexpectedly returned")
		}
		session, err := Acquire(t.Context(), input.Work, input.Proof, cfg)
		if err != nil {
			t.Fatal("acquire child session")
		}
		if input.Phase == "closer-failure" {
			err = session.WithDatabase(t.Context(), input.Release, input.Attempt, func(_ context.Context, _ *pgx.Conn, resources *Resources) error {
				return resources.Register(func() error { return fmt.Errorf("invented closer failure") })
			})
			if !errors.Is(err, ErrCleanup) || !errors.Is(session.Close(), ErrCleanup) {
				t.Fatal("closer failure was not retained")
			}
			if !errors.Is(Drain(t.Context(), input.Work, input.Proof, cfg), ErrLocked) {
				t.Fatal("closer failure released proof lock")
			}
			if _, err = fmt.Fprintln(os.Stdout, "ready"); err != nil {
				t.Fatal("signal child")
			}
			<-t.Context().Done()
			t.Fatal("child unexpectedly returned")
		}
		err = session.WithDatabase(t.Context(), input.Release, input.Attempt, func(ctx context.Context, _ *pgx.Conn, _ *Resources) error {
			if _, writeErr := fmt.Fprintln(os.Stdout, "ready"); writeErr != nil {
				return writeErr
			}
			<-ctx.Done()
			return ctx.Err()
		})
		if err != nil {
			t.Fatal("child database failed")
		}
		t.Fatal("child unexpectedly returned")
	}
	for _, phase := range []string{"before-create", "after-create", "closer-failure"} {
		t.Run(phase, func(t *testing.T) { testSessionCrash(t, phase) })
	}
}

func testSessionCrash(t *testing.T, phase string) {
	f := newDatabaseFixture(t)
	entry, err := newEntry(f.work, f.proof, f.release, f.attempt, 0)
	require.NoError(t, err)
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, f.admin, entry.Name, f.runKey) })
	input, err := json.Marshal(crashInput{Phase: phase, Work: f.work, Proof: f.proof, Attempt: f.attempt, Release: f.release, BuilderURL: f.cfg.BuilderURL, Template: f.cfg.Template})
	require.NoError(t, err)
	ctx := testwait.Context(t, t.Context())
	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestSession_DrainsAfterProcessCrash$")
	cmd.Env = append(os.Environ(), "PROOFDB_TEST_CHILD=1")
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line
	}()
	select {
	case line := <-ready:
		require.Equal(t, "ready\n", line)
	case <-ctx.Done():
		t.Fatal("child did not become ready")
	}
	require.Equal(t, phase != "before-create", f.exists(t, entry.Name))
	if phase == "closer-failure" {
		require.ErrorIs(t, Drain(ctx, f.work, f.proof, f.cfg), ErrLocked)
		require.True(t, f.exists(t, entry.Name))
	}
	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()
	waited = true
	session, err := Acquire(ctx, f.work, f.proof, f.cfg)
	require.NoError(t, err)
	require.False(t, f.exists(t, entry.Name))
	require.NoError(t, session.Close())
}

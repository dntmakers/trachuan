package output

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGate_ParentCannotOpenChild(t *testing.T) {
	for _, marker := range []string{"", "not-a-token", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		t.Setenv(ChildEnvName(), marker)
		var out, errout bytes.Buffer
		gate, closeChild := OpenChild(&out, &errout)
		require.Nil(t, gate)
		require.Nil(t, closeChild)
	}
}

func TestGate_PublicReleasesHeldOutput(t *testing.T) {
	var out, errout bytes.Buffer
	gate := New(&out, &errout, true)
	_, err := io.WriteString(gate.Stdout(), "first\n")
	require.NoError(t, err)
	_, err = io.WriteString(gate.Stderr(), "error\n")
	require.NoError(t, err)
	require.Empty(t, out.String())
	require.Empty(t, errout.String())
	gate.Classify(false)
	_, err = io.WriteString(gate.Stdout(), "second\n")
	require.NoError(t, err)
	require.Equal(t, "first\nsecond\n", out.String())
	require.Equal(t, "error\n", errout.String())
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("output rejected") }

func TestGate_PublicFlushFailure(t *testing.T) {
	gate := New(failingWriter{}, io.Discard, true)
	_, err := io.WriteString(gate.Stdout(), "held output")
	require.NoError(t, err)
	gate.Classify(false)
	require.Error(t, gate.Err())
}

func TestGate_PrivateKeepsOutput(t *testing.T) {
	for _, classify := range []bool{false, true} {
		var out, errout bytes.Buffer
		gate := New(&out, &errout, true)
		_, err := io.WriteString(gate.Stdout(), "secret one\n")
		require.NoError(t, err)
		_, err = io.WriteString(gate.Stderr(), "secret two\n")
		require.NoError(t, err)
		if classify {
			gate.Classify(true)
		}
		gate.Close()
		require.Equal(t, "frameworks build started\n", out.String())
		require.Empty(t, errout.String())
		require.Contains(t, string(gate.Diagnostics()), "secret one")
		require.Contains(t, string(gate.Diagnostics()), "secret two")
	}
}

type redactedError struct{ cause error }

func (e redactedError) Error() string { return "redacted" }
func (e redactedError) Unwrap() error { return e.cause }

func TestGate_ErrorCausesStayPrivate(t *testing.T) {
	var out, errout bytes.Buffer
	gate := New(&out, &errout, true)
	gate.RecordError(fmt.Errorf("wrapper: %w", redactedError{cause: errors.New("private detail")}))
	gate.Close()
	require.Contains(t, string(gate.Diagnostics()), "private detail")
	require.Empty(t, errout.String())
}

func TestGate_DefaultLoggerStaysPrivate(t *testing.T) {
	var out, errout bytes.Buffer
	gate := New(&out, &errout, true)
	restore := gate.InstallLogger()
	defer restore()
	slog.Info("private log message")
	gate.Close()
	require.Equal(t, "frameworks build started\n", out.String())
	require.Empty(t, errout.String())
	require.Contains(t, string(gate.Diagnostics()), "private log message")
}

func TestGate_RestoresStandardLogger(t *testing.T) {
	oldWriter, oldFlags := log.Writer(), log.Flags()
	defer func() { log.SetOutput(oldWriter); log.SetFlags(oldFlags) }()
	var original, out, errout bytes.Buffer
	log.SetOutput(&original)
	log.SetFlags(log.Lshortfile)
	gate := New(&out, &errout, true)
	restore := gate.InstallLogger()
	restore()
	require.Same(t, &original, log.Writer())
	require.Equal(t, log.Lshortfile, log.Flags())
}

func TestGate_SilentPrivate(t *testing.T) {
	var out, errout bytes.Buffer
	gate := New(&out, &errout, false)
	_, err := io.WriteString(gate.Stderr(), "private\n")
	require.NoError(t, err)
	gate.Close()
	require.Empty(t, out.String())
	require.Empty(t, errout.String())
	require.Contains(t, string(gate.Diagnostics()), "private")
}

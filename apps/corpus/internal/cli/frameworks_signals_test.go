package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
)

func TestFrameworksSignalContextHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_SIGNAL_CONTEXT_HELPER") != "1" {
		return
	}
	ctx, stop := FrameworksSignalContext(context.Background())
	_, _ = fmt.Fprintln(os.Stdout, "ready")
	<-ctx.Done()
	cause, ok := context.Cause(ctx).(frameworksSignal)
	if !ok {
		os.Exit(2)
	}
	_, _ = fmt.Fprintln(os.Stdout, cause.Signal().String())
	stop()
	os.Exit(0)
}

func TestFrameworksSignalContext_PreservesSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestFrameworksSignalContextHelper$")
			cmd.Env = append(os.Environ(), "FRAMEWORKS_SIGNAL_CONTEXT_HELPER=1")
			stdout, err := cmd.StdoutPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			lines := make(chan string, 2)
			go func() {
				scanner := bufio.NewScanner(stdout)
				for scanner.Scan() {
					lines <- scanner.Text()
				}
			}()
			select {
			case line := <-lines:
				require.Equal(t, "ready", line)
			case <-testwait.Context(t, context.Background()).Done():
				t.Fatal("helper did not start")
			}
			require.NoError(t, cmd.Process.Signal(sig))
			select {
			case line := <-lines:
				require.Equal(t, sig.String(), line)
			case <-testwait.Context(t, context.Background()).Done():
				t.Fatal("helper did not receive signal")
			}
			require.NoError(t, cmd.Wait())
		})
	}
}

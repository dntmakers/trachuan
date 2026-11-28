package cli

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

type frameworksSignal struct{ signal os.Signal }

func (s frameworksSignal) Error() string     { return "frameworks interrupted" }
func (s frameworksSignal) Signal() os.Signal { return s.signal }

func FrameworksSignalContext(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case sig := <-signals:
			cancel(frameworksSignal{signal: sig})
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(signals)
		cancel(context.Canceled)
		<-done
	}
}

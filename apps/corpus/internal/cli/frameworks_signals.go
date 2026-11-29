package cli

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

type frameworksSignal struct{ signal os.Signal }

func (s frameworksSignal) Error() string     { return "frameworks interrupted" }
func (s frameworksSignal) Signal() os.Signal { return s.signal }

type frameworksSignalRelayKey struct{}

type frameworksSignalRelay struct {
	mu      sync.Mutex
	process *os.Process
	pending map[os.Signal]bool
}

func (r *frameworksSignalRelay) forward(sig os.Signal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.process == nil {
		r.pending[sig] = true
		return
	}
	_ = r.process.Signal(sig)
}

func (r *frameworksSignalRelay) bind(process *os.Process) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.process = process
	for sig := range r.pending {
		_ = process.Signal(sig)
		delete(r.pending, sig)
	}
}

func (r *frameworksSignalRelay) unbind() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.process = nil
}

func FrameworksSignalContext(parent context.Context) (context.Context, func()) {
	base, cancel := context.WithCancelCause(parent)
	relay := &frameworksSignalRelay{pending: make(map[os.Signal]bool)}
	ctx := context.WithValue(base, frameworksSignalRelayKey{}, relay)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case sig := <-signals:
				if ctx.Err() == nil {
					cancel(frameworksSignal{signal: sig})
				} else {
					relay.forward(sig)
				}
			case <-stop:
				return
			}
		}
	}()
	var once sync.Once
	return ctx, func() {
		once.Do(func() {
			signal.Stop(signals)
			close(stop)
			cancel(context.Canceled)
			<-done
		})
	}
}

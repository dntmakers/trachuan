package output

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
)

type Gate struct {
	mu         sync.Mutex
	out        io.Writer
	errout     io.Writer
	stdout     bytes.Buffer
	stderr     bytes.Buffer
	private    bytes.Buffer
	classified bool
	isPrivate  bool
	announce   bool
	forward    bool
	report     func(bool)
}

type writer struct {
	gate   *Gate
	stderr bool
}

func New(out, errout io.Writer, announce bool) *Gate {
	return &Gate{out: out, errout: errout, announce: announce}
}

func (g *Gate) Stdout() io.Writer { return writer{gate: g} }
func (g *Gate) Stderr() io.Writer { return writer{gate: g, stderr: true} }

func (w writer) ClassifyFrameworksOutput(private bool) { w.gate.Classify(private) }

func (w writer) Write(p []byte) (int, error) {
	g := w.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.forward {
		if w.stderr {
			return g.errout.Write(p)
		}
		return g.out.Write(p)
	}
	if !g.classified {
		if w.stderr {
			return g.stderr.Write(p)
		}
		return g.stdout.Write(p)
	}
	if g.isPrivate {
		return g.private.Write(p)
	}
	if w.stderr {
		return g.errout.Write(p)
	}
	return g.out.Write(p)
}

func (g *Gate) Classify(private bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.classified {
		return
	}
	g.classified, g.isPrivate = true, private
	if g.report != nil {
		g.report(private)
	}
	if g.forward {
		return
	}
	if private {
		if g.announce {
			_, _ = io.WriteString(g.out, "frameworks build started\n")
		}
		_, _ = g.stdout.WriteTo(&g.private)
		_, _ = g.stderr.WriteTo(&g.private)
		return
	}
	_, _ = g.stdout.WriteTo(g.out)
	_, _ = g.stderr.WriteTo(g.errout)
}

func (g *Gate) Close() { g.Classify(true) }

func (g *Gate) RecordError(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for depth := 0; err != nil && depth < 32; depth++ {
		_, _ = fmt.Fprintln(&g.private, err)
		err = errors.Unwrap(err)
	}
}

func (g *Gate) Diagnostics() []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.classified && !g.isPrivate {
		return nil
	}
	return append([]byte(nil), g.private.Bytes()...)
}

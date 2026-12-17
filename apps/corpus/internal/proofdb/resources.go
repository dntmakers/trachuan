//go:build frameworksproof

package proofdb

import (
	"errors"
	"sync"
)

type Resources struct {
	mu      sync.Mutex
	closed  bool
	closers []func() error
}

func (r *Resources) Register(close func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || close == nil {
		return ErrCleanup
	}
	r.closers = append(r.closers, close)
	return nil
}

func (r *Resources) close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrCleanup
	}
	r.closed = true
	closers := r.closers
	r.closers = nil
	r.mu.Unlock()
	var result error
	for i := len(closers) - 1; i >= 0; i-- {
		result = errors.Join(result, closeResource(closers[i]))
	}
	return result
}

func closeResource(close func() error) (result error) {
	defer func() {
		if recover() != nil {
			result = ErrCleanup
		}
	}()
	return close()
}

package release

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func TestResolver_FailedValidationBlocksPendingGrant(t *testing.T) {
	r, _, engine := resolverFixture(t)
	entered, proceed := make(chan struct{}), make(chan struct{})
	var calls, opened atomic.Int32
	r.afterOpen = func() {
		if opened.Add(1) == 1 {
			close(entered)
			<-proceed
		}
	}
	r.mu.Lock()
	r.active = map[string]string{"vn": "corpus_vn_20990103"}
	r.entries = map[string]*cacheEntry{"corpus_vn_20990103": {country: "vn", name: "20990103", engine: engine, validatePool: func(context.Context) error {
		if calls.Add(1) == 2 {
			return errors.New("ping failed")
		}
		return nil
	}}}
	r.mu.Unlock()
	type result struct {
		lease *Lease
		err   error
	}
	resultCh := make(chan result, 1)
	go func() { lease, err := r.Resolve(t.Context(), "vn", ""); resultCh <- result{lease, err} }()
	<-entered
	second, err := r.Resolve(t.Context(), "vn", "")
	if second != nil {
		second.Done()
	}
	lease := r.ReadyLaw("corpus_vn_20990103")
	if lease != nil {
		lease.Done()
	}
	close(proceed)
	got := <-resultCh
	if got.lease != nil {
		got.lease.Done()
	}
	require.Error(t, err)
	require.Nil(t, second)
	require.Nil(t, lease)
	require.Error(t, got.err)
	require.Nil(t, got.lease)
}

func TestResolver_WaitsForInFlightValidation(t *testing.T) {
	for _, test := range []struct {
		name    string
		pingErr error
		cancel  bool
	}{
		{name: "success"},
		{name: "failure", pingErr: errors.New("ping failed")},
		{name: "canceled", cancel: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, _, engine := resolverFixture(t)
			firstOpened, grantFirst := make(chan struct{}), make(chan struct{})
			secondPing, finishPing, waiting := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var calls, opened atomic.Int32
			r.afterOpen = func() {
				if opened.Add(1) == 1 {
					close(firstOpened)
					<-grantFirst
				}
			}
			r.validationWait = func() { close(waiting) }
			r.mu.Lock()
			r.active = map[string]string{"vn": "corpus_vn_20990103"}
			r.entries = map[string]*cacheEntry{"corpus_vn_20990103": {country: "vn", name: "20990103", engine: engine, validatePool: func(context.Context) error {
				if calls.Add(1) == 2 {
					close(secondPing)
					<-finishPing
					return test.pingErr
				}
				return nil
			}}}
			r.mu.Unlock()
			type result struct {
				lease *Lease
				err   error
			}
			first, second := make(chan result, 1), make(chan result, 1)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() { lease, err := r.Resolve(ctx, "vn", ""); first <- result{lease, err} }()
			<-firstOpened
			go func() { lease, err := r.Resolve(t.Context(), "vn", ""); second <- result{lease, err} }()
			<-secondPing
			close(grantFirst)
			var gotFirst result
			early := false
			select {
			case gotFirst = <-first:
				early = true
			case <-waiting:
			}
			if test.cancel && !early {
				cancel()
				gotFirst = <-first
			}
			close(finishPing)
			if !early && !test.cancel {
				gotFirst = <-first
			}
			gotSecond := <-second
			if gotFirst.lease != nil {
				gotFirst.lease.Done()
			}
			if gotSecond.lease != nil {
				gotSecond.lease.Done()
			}
			require.False(t, early, "granted before validation completed")
			if test.cancel {
				require.ErrorIs(t, gotFirst.err, context.Canceled)
				require.Nil(t, gotFirst.lease)
				require.NoError(t, gotSecond.err)
			} else if test.pingErr != nil {
				require.Error(t, gotFirst.err)
				require.Nil(t, gotFirst.lease)
				require.Error(t, gotSecond.err)
			} else {
				require.NoError(t, gotFirst.err)
				require.NotNil(t, gotFirst.lease)
				require.NoError(t, gotSecond.err)
				require.NotNil(t, gotSecond.lease)
			}
		})
	}
}

func TestResolver_FrameworksABARejectsStaleObservation(t *testing.T) {
	const a = "frameworks_20990103"
	const b = "frameworks_20990104"
	store := &fakeStore{active: a}
	r := &Resolver{Auth: store, Clock: time.Now, Frameworks: &serve.Options{}, OpenFrameworks: func(context.Context, string) (*serve.Engine, func(), error) { return &serve.Engine{}, nil, nil }}
	t.Cleanup(r.Close)
	name, _, generation, err := r.resolveName(t.Context(), "vn", "")
	require.NoError(t, err)
	proceed := make(chan struct{})
	result := make(chan Readiness, 1)
	go func() {
		<-proceed
		result <- r.readinessForObservation("vn", name, generation, nil)
	}()
	store.active = b
	_, _, _, err = r.resolveName(t.Context(), "vn", "")
	require.NoError(t, err)
	store.active = a
	_, _, _, err = r.resolveName(t.Context(), "vn", "")
	require.NoError(t, err)
	opened := r.refreshFrameworks(t.Context())
	require.NotNil(t, opened)
	require.NoError(t, (<-opened).Err)
	r.mu.Lock()
	r.entries[a].identity = ServingIdentity{Database: a, OID: 1, Release: "20990103", QueryHash: "hash"}
	r.mu.Unlock()
	close(proceed)
	got := <-result
	require.Equal(t, ReadinessWaiting, got.State)
}

func TestResolver_FrameworksRejectsOldGenerationLease(t *testing.T) {
	const a = "frameworks_20990103"
	store := &fakeStore{active: a}
	r := &Resolver{Auth: store, Clock: time.Now, Frameworks: &serve.Options{}, OnActivate: func(string, uint64) {}, OpenFrameworks: func(context.Context, string) (*serve.Engine, func(), error) { return &serve.Engine{}, nil, nil }}
	t.Cleanup(r.Close)
	_, _, generation, err := r.resolveName(t.Context(), "vn", "")
	require.NoError(t, err)
	type outcome struct {
		lease *Lease
		err   error
	}
	proceed := make(chan struct{})
	result := make(chan outcome, 1)
	go func() {
		<-proceed
		lease, grantErr := r.readyFrameworks(a, "20990103", generation)
		result <- outcome{lease, grantErr}
	}()
	store.active = "frameworks_20990104"
	_, _, _, err = r.resolveName(t.Context(), "vn", "")
	require.NoError(t, err)
	store.active = a
	_, _, _, err = r.resolveName(t.Context(), "vn", "")
	require.NoError(t, err)
	opened := r.refreshFrameworks(t.Context())
	require.NotNil(t, opened)
	require.NoError(t, (<-opened).Err)
	close(proceed)
	got := <-result
	if got.lease != nil {
		got.lease.Done()
	}
	require.Error(t, got.err)
	require.Nil(t, got.lease)
}

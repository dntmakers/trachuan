package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func TestResolver_ServingReadinessWaitsForChangedPointer(t *testing.T) {
	r, store, _ := resolverFixture(t)
	lease := takeLease(t, r, "")
	lease.Done()
	r.mu.Lock()
	r.entries["corpus_vn_20990103"].identity = ServingIdentity{
		Database:  "corpus_vn_20990103",
		OID:       41001,
		Release:   "20990103",
		QueryHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	r.mu.Unlock()
	store.mu.Lock()
	store.active = "corpus_vn_20990104"
	store.mu.Unlock()

	got := r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessWaiting, got.State)
	require.Empty(t, got.Database)
	require.Zero(t, got.OID)
	require.Empty(t, got.Release)
	require.Empty(t, got.QueryHash)
}

func TestResolver_ServingReadinessWaitsWhenNoDatabaseIsSelected(t *testing.T) {
	r := &Resolver{Auth: &fakeStore{}, Clock: time.Now, Frameworks: &serve.Options{}}
	r.mu.Lock()
	r.active = map[string]string{"vn": "frameworks_20990103"}
	r.generation = 6
	r.mu.Unlock()
	t.Cleanup(r.Close)

	got := r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessAbsent, got.State)
	require.Equal(t, uint64(7), got.Generation)
	_, err := r.Resolve(t.Context(), "vn", "")
	require.ErrorIs(t, err, ErrExpired)
	require.Empty(t, got.Database)
	require.Zero(t, got.OID)
	require.Empty(t, got.Release)
	require.Empty(t, got.QueryHash)
}

func TestResolver_ServingReadinessReportsAuthError(t *testing.T) {
	r := &Resolver{Auth: &fakeStore{err: errors.New("auth unavailable")}, Clock: time.Now}
	t.Cleanup(r.Close)

	got := r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessError, got.State)
	require.Empty(t, got.Database)
	require.Zero(t, got.OID)
	require.Empty(t, got.Release)
	require.Empty(t, got.QueryHash)
}

func TestResolver_ServingReadinessReturnsCapturedIdentity(t *testing.T) {
	r, _, engine := resolverFixture(t)
	const name = "corpus_vn_20990103"
	identity := ServingIdentity{
		Database:  name,
		OID:       41001,
		Release:   "20990103",
		QueryHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	r.mu.Lock()
	r.active = map[string]string{"vn": name}
	r.generation = 7
	r.entries = map[string]*cacheEntry{
		name: {country: "vn", name: "20990103", engine: engine, identity: identity, generation: 7},
	}
	r.mu.Unlock()
	got := r.ServingReadiness(t.Context(), "vn")

	require.Equal(t, ReadinessReady, got.State)
	require.Equal(t, uint64(7), got.Generation)
	require.Equal(t, identity, got.ServingIdentity)
}

func TestResolver_ServingReadinessWaitsForFrameworksOpen(t *testing.T) {
	const database = "frameworks_20990103"
	identity := ServingIdentity{
		Database:  database,
		OID:       42001,
		Release:   "20990103",
		QueryHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	entered, proceed := make(chan struct{}), make(chan struct{})
	r := &Resolver{
		Auth:       &fakeStore{active: database},
		Clock:      time.Now,
		Frameworks: &serve.Options{},
		OpenFrameworks: func(ctx context.Context, _ string) (*serve.Engine, func(), error) {
			close(entered)
			select {
			case <-proceed:
				return &serve.Engine{}, nil, nil
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		},
	}
	t.Cleanup(r.Close)
	opened := r.refreshFrameworks(t.Context())
	<-entered
	r.mu.Lock()
	r.entries[database].identity = identity
	r.mu.Unlock()

	got := r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessWaiting, got.State)
	require.Empty(t, got.Database)
	close(proceed)
	require.NoError(t, (<-opened).Err)

	got = r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessReady, got.State)
	require.Equal(t, identity, got.ServingIdentity)
}

func TestResolver_ServingReadinessWaitsForFrameworksOpenError(t *testing.T) {
	const database = "frameworks_20990103"
	identity := ServingIdentity{
		Database:  database,
		OID:       42001,
		Release:   "20990103",
		QueryHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	r := &Resolver{Auth: &fakeStore{active: database}, Clock: time.Now, Frameworks: &serve.Options{}}
	r.mu.Lock()
	r.active = map[string]string{"vn": database}
	r.entries = map[string]*cacheEntry{
		database: {country: "vn", name: "20990103", openErr: errors.New("open failed"), frameworks: &serve.Engine{}, identity: identity},
	}
	r.mu.Unlock()
	t.Cleanup(r.Close)

	got := r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessWaiting, got.State)
	require.Empty(t, got.Database)
	require.Zero(t, got.OID)
	require.Empty(t, got.Release)
	require.Empty(t, got.QueryHash)
}

func TestResolver_ServingReadinessRejectsStaleAbsentObservation(t *testing.T) {
	r := &Resolver{}
	r.mu.Lock()
	r.active = map[string]string{"vn": "frameworks_20990103"}
	r.generation = 9
	r.mu.Unlock()

	got := r.readinessForObservation("vn", "", 8, errNoActiveRelease)
	require.Equal(t, ReadinessWaiting, got.State)
	require.Equal(t, uint64(9), got.Generation)
	require.Empty(t, got.Database)
}

func TestResolver_ServingReadinessTracksCachedLawValidation(t *testing.T) {
	r, _, engine := resolverFixture(t)
	const database = "corpus_vn_20990103"
	identity := ServingIdentity{
		Database:  database,
		OID:       41001,
		Release:   "20990103",
		QueryHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	calls := 0
	entry := &cacheEntry{
		country:    "vn",
		name:       "20990103",
		engine:     engine,
		identity:   identity,
		generation: 5,
		validatePool: func(context.Context) error {
			calls++
			if calls == 1 {
				return errors.New("temporary ping failure")
			}
			return nil
		},
	}
	r.mu.Lock()
	r.active = map[string]string{"vn": database}
	r.generation = 5
	r.entries = map[string]*cacheEntry{database: entry}
	r.mu.Unlock()

	lease, err := r.Resolve(t.Context(), "vn", "")
	require.Error(t, err)
	require.Nil(t, lease)
	got := r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessWaiting, got.State)
	require.Empty(t, got.Database)

	lease, err = r.Resolve(t.Context(), "vn", "")
	require.NoError(t, err)
	require.NotNil(t, lease)
	lease.Done()
	got = r.ServingReadiness(t.Context(), "vn")
	require.Equal(t, ReadinessReady, got.State)
	require.Equal(t, identity, got.ServingIdentity)
	require.Equal(t, 2, calls)
}

func TestResolver_ReadinessAgreesWithResolve(t *testing.T) {
	for _, test := range []struct {
		name           string
		active         string
		authErr        error
		openErr        error
		wantState      ReadinessState
		wantResolveErr bool
		wantExpired    bool
		closed         bool
	}{
		{name: "ready", active: "corpus_vn_20990103", wantState: ReadinessReady},
		{name: "absent", wantState: ReadinessAbsent, wantResolveErr: true, wantExpired: true},
		{name: "auth error", authErr: errors.New("auth unavailable"), wantState: ReadinessError, wantResolveErr: true},
		{name: "open waiting", active: "corpus_vn_20990103", openErr: errors.New("open failed"), wantState: ReadinessWaiting, wantResolveErr: true},
		{name: "closed waiting", active: "corpus_vn_20990103", wantState: ReadinessWaiting, wantResolveErr: true, closed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			engine := &retrieval.Engine{}
			r := &Resolver{
				Auth:  &fakeStore{active: test.active, err: test.authErr},
				Clock: time.Now,
				Open: func(context.Context, string) (*retrieval.Engine, func(), error) {
					return engine, nil, test.openErr
				},
			}
			t.Cleanup(r.Close)
			if test.closed {
				r.mu.Lock()
				r.closed = true
				r.mu.Unlock()
			}

			lease, resolveErr := r.Resolve(t.Context(), "vn", "")
			if test.wantResolveErr {
				require.Error(t, resolveErr)
				if test.wantExpired {
					require.ErrorIs(t, resolveErr, ErrExpired)
				}
			} else {
				require.NoError(t, resolveErr)
				r.mu.Lock()
				r.entries[test.active].identity = ServingIdentity{
					Database:  test.active,
					OID:       41001,
					Release:   "20990103",
					QueryHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				}
				r.mu.Unlock()
				lease.Done()
			}
			readiness := r.ServingReadiness(t.Context(), "vn")
			require.Equal(t, test.wantState, readiness.State)
			require.Equal(t, resolveErr == nil, readiness.State == ReadinessReady)
		})
	}
}

func TestResolver_ServingReadinessRejectsMixedObservation(t *testing.T) {
	r, _, _ := resolverFixture(t)
	const oldName = "corpus_vn_20990103"
	identity := ServingIdentity{
		Database:  oldName,
		OID:       41001,
		Release:   "20990103",
		QueryHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	r.mu.Lock()
	r.active = map[string]string{"vn": "corpus_vn_20990104"}
	r.generation = 8
	r.entries = map[string]*cacheEntry{
		oldName: {country: "vn", name: "20990103", engine: &retrieval.Engine{}, identity: identity},
	}
	r.mu.Unlock()
	got := r.readinessForObservation("vn", oldName, 7, nil)

	require.Equal(t, ReadinessWaiting, got.State)
	require.Empty(t, got.Database)
	require.Zero(t, got.OID)
	require.Empty(t, got.Release)
	require.Empty(t, got.QueryHash)
}

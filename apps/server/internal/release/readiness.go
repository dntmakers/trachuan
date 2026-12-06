package release

import (
	"context"
	"errors"
	"strings"
)

type ServingIdentity struct {
	Database  string
	OID       uint32
	Release   string
	QueryHash string
}

type ReadinessState string

const (
	ReadinessReady   ReadinessState = "ready"
	ReadinessWaiting ReadinessState = "waiting"
	ReadinessAbsent  ReadinessState = "absent"
	ReadinessError   ReadinessState = "error"
)

type Readiness struct {
	State      ReadinessState
	Generation uint64
	ServingIdentity
}

func (r *Resolver) ServingReadiness(ctx context.Context, country string) Readiness {
	name, _, generation, err := r.resolveName(ctx, country, "")
	return r.readinessForObservation(country, name, generation, err)
}

func (r *Resolver) readinessForObservation(country, name string, generation uint64, observationErr error) Readiness {
	r.mu.Lock()
	defer r.mu.Unlock()
	readiness, _, _ := r.selectionLocked(country, name, generation, observationErr, false, nil)
	return readiness
}

type validationPending struct {
	done <-chan struct{}
}

func (validationPending) Error() string { return "validation pending" }

func (r *Resolver) selectionLocked(country, name string, generation uint64, observationErr error, grant bool, expected *cacheEntry) (Readiness, *Lease, error) {
	waiting := Readiness{State: ReadinessWaiting, Generation: r.generation}
	if r.closed {
		return waiting, nil, ErrExpired
	}
	if observationErr != nil {
		if errors.Is(observationErr, errNoActiveRelease) {
			if r.generation == generation && r.active[country] == "" {
				return Readiness{State: ReadinessAbsent, Generation: generation}, nil, ErrExpired
			}
			return waiting, nil, ErrExpired
		}
		return Readiness{State: ReadinessError, Generation: r.generation}, nil, observationErr
	}
	entry := r.entries[name]
	if r.generation != generation || r.active[country] != name || entry == nil || (expected != nil && entry != expected) || entry.generation != generation || entry.retired || entry.openErr != nil || (r.Frameworks != nil && entry.frameworks == nil) || (r.Frameworks == nil && entry.engine == nil) {
		return waiting, nil, ErrExpired
	}
	if entry.opening {
		if entry.revalidating && entry.openingDone != nil {
			return waiting, nil, validationPending{done: entry.openingDone}
		}
		return waiting, nil, ErrExpired
	}
	if entry.validationErr != nil {
		return waiting, nil, entry.validationErr
	}
	if grant {
		entry.leases++
		lease := &Lease{Engine: entry.engine, Frameworks: entry.frameworks, Release: strings.TrimPrefix(name, r.prefix(country)), Generation: generation, done: func() { r.finish(entry) }}
		return Readiness{State: ReadinessReady, Generation: generation, ServingIdentity: entry.identity}, lease, nil
	}
	if entry.identity.Database != name || entry.identity.OID == 0 || entry.identity.Release != strings.TrimPrefix(name, r.prefix(country)) || entry.identity.QueryHash == "" {
		return waiting, nil, ErrExpired
	}
	return Readiness{State: ReadinessReady, Generation: generation, ServingIdentity: entry.identity}, nil, nil
}

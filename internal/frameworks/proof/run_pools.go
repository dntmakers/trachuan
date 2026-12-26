//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"slices"

	"danny.vn/trachuan/internal/frameworks/parse"
)

const poolsGate = "pools"

var errPoolEvidence = codedSentinel{message: "pool evidence incomplete", code: CodeEvidence}

type poolEdge struct{ old, next string }

func (e poolEdge) key() string { return e.old + ":" + e.next }

func ReadPoolRow(ctx context.Context, db PoolDatabase, table parse.Table, release ReplayRelease, runtime map[string]string) (PoolRow, error) {
	snapshot, err := ReadPoolSnapshot(ctx, db, table)
	if err != nil {
		return PoolRow{}, restoredFailure(ctx, err)
	}
	return NewPoolRow(release, runtime, snapshot)
}

func NewPoolRow(release ReplayRelease, runtime map[string]string, snapshot PoolSnapshot) (PoolRow, error) {
	if err := checkPoolDates(snapshot); err != nil {
		return PoolRow{}, err
	}
	stored := make([]VersionKey, 0, len(snapshot.Versions))
	for _, version := range snapshot.Versions {
		stored = append(stored, version.Key)
	}
	if !slices.Equal(stored, release.Versions) {
		return PoolRow{}, fail(CodeBinding, errors.New("restored versions differ from the bound membership"))
	}
	row := PoolRow{
		Version: 1, Release: release.Binding.Rel,
		Bindings:   poolBindings(release.Dump, release.Binding.Identity),
		Membership: slices.Clone(release.Versions), RuntimeDeltas: []PoolRuntimeDelta{}, Snapshot: snapshot,
	}
	for _, name := range []string{"go", "golang.org/x/text"} {
		previous, current := release.LexicalRuntime[name], runtime[name]
		if previous == "" || current == "" {
			return PoolRow{}, errPoolEvidence
		}
		if previous != current {
			row.RuntimeDeltas = append(row.RuntimeDeltas, PoolRuntimeDelta{Name: name, Previous: previous, Current: current})
		}
	}
	if !validPoolRow(row) {
		return PoolRow{}, errPoolEvidence
	}
	return row, nil
}

func poolBindings(dump, identity Member) map[string]PoolBinding {
	return map[string]PoolBinding{
		"dump":     {Size: dump.Size, SHA256: dump.SHA256},
		"identity": {Size: identity.Size, SHA256: identity.SHA256},
	}
}

func ComparePoolRows(f *Frozen, rows []PoolRow) ([]GateResult, error) {
	stored, err := poolRowsByRelease(f, rows)
	if err != nil {
		return nil, err
	}
	edges := poolEdges(f)
	gates := make([]GateResult, 0, len(edges))
	for _, edge := range edges {
		old, next := stored[edge.old], stored[edge.next]
		signed := readWithNullBlocks(f, edge, old.Snapshot, next.Snapshot)
		code := ComparePools(signed, next.Snapshot, poolEntrants(old.Membership, next.Membership))
		gates = append(gates, GateResult{Gate: poolsGate, Key: edge.key(), Pass: code == "", Reason: string(code)})
	}
	return gates, nil
}

func poolRowsByRelease(f *Frozen, rows []PoolRow) (map[string]PoolRow, error) {
	versions := map[string][]VersionKey{}
	pools := map[string][]VersionKey{}
	for _, pool := range f.Pools {
		keys := poolVersionKeys(pool)
		pools[pool.Name], versions[pool.Baseline.Rel], versions[pool.Trial.Rel] = keys, keys, keys
	}
	active := f.Baseline.Active
	versions[active.Rel] = pools["base"]
	bindings := map[string]map[string]PoolBinding{active.Rel: poolBindings(active.Dump, active.Identity)}
	for name, run := range f.Baseline.Recorded {
		versions[run.Rel], bindings[run.Rel] = pools[name], poolBindings(run.Dump, run.Identity)
	}
	stored := make(map[string]PoolRow, len(rows))
	for _, row := range rows {
		membership, known := versions[row.Release]
		_, duplicate := stored[row.Release]
		if !known || duplicate || !slices.Equal(row.Membership, membership) {
			return nil, errPoolEvidence
		}
		for name, want := range bindings[row.Release] {
			if row.Bindings[name] != want {
				return nil, errPoolEvidence
			}
		}
		stored[row.Release] = row
	}
	if len(stored) != len(versions) {
		return nil, errPoolEvidence
	}
	return stored, nil
}

func originalEdges(f *Frozen) []poolEdge {
	var edges []poolEdge
	original := map[string]string{"base": f.Baseline.Active.Rel}
	for name, run := range f.Baseline.Recorded {
		original[name] = run.Rel
	}
	for _, pool := range f.Pools {
		if rel, ok := original[pool.Name]; ok {
			edges = append(edges, poolEdge{rel, pool.Baseline.Rel})
		}
	}
	return edges
}

func poolEdges(f *Frozen) []poolEdge {
	edges := originalEdges(f)
	for _, pool := range f.Pools {
		edges = append(edges, poolEdge{pool.Baseline.Rel, pool.Trial.Rel})
	}
	for i, smaller := range f.Pools {
		for _, larger := range f.Pools[i+1:] {
			edges = append(edges, poolEdge{smaller.Baseline.Rel, larger.Baseline.Rel}, poolEdge{smaller.Trial.Rel, larger.Trial.Rel})
		}
	}
	return edges
}

func poolEntrants(old, next []VersionKey) []VersionKey {
	var entrants []VersionKey
	for _, key := range next {
		if !slices.Contains(old, key) {
			entrants = append(entrants, key)
		}
	}
	return entrants
}

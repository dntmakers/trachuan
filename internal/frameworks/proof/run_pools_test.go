//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func poolSnapshotOf(codes ...string) PoolSnapshot {
	hash := strings.Repeat("a", 64)
	s := PoolSnapshot{SchemaVersion: 2, ParseVersion: 7, Versions: []PoolVersion{}, Frameworks: []PoolRecord{}, Membership: []PoolRecord{}, LawBasis: []PoolRecord{}, Mappings: []PoolMapping{}, Unresolved: []PoolRecord{}, Controls: []PoolRecord{}, Chunks: []PoolChunkRecord{}}
	for i, code := range codes {
		key := VersionKey{Code: code, Version: "v1"}
		s.Versions = append(s.Versions, PoolVersion{Key: key, Hash: hash, Released: "36160", Ordinal: i + 1})
		s.Frameworks = append(s.Frameworks, PoolRecord{Key: code, Hash: hash})
		s.Membership = append(s.Membership, PoolRecord{Version: key, Key: `["source_file","a","b"]`, Hash: hash})
		s.Controls = append(s.Controls, PoolRecord{Version: key, Key: "A", Hash: hash})
		s.Chunks = append(s.Chunks, PoolChunkRecord{Version: key, Key: PoolChunkKey{Handle: "A", Index: "body"}, Hash: hash, VectorHash: hash})
	}
	return s
}

var poolRuntime = map[string]string{"go": "go1.27.3", "golang.org/x/text": "v0.40.0"}

func poolReplay(t *testing.T) (*Frozen, []ReplayRelease) {
	t.Helper()
	f := replayFrozen()
	releases, err := ReplayReleases(f, replayPairs(t, f))
	require.NoError(t, err)
	for i := range releases {
		releases[i].LexicalRuntime = poolRuntime
	}
	return f, releases
}

func replayCodes(release ReplayRelease) []string {
	var codes []string
	for _, key := range release.Versions {
		codes = append(codes, key.Code)
	}
	return codes
}

func poolRows(t *testing.T, releases []ReplayRelease, change map[string]func(*PoolSnapshot)) []PoolRow {
	t.Helper()
	rows := make([]PoolRow, 0, len(releases))
	for _, release := range releases {
		snapshot := poolSnapshotOf(replayCodes(release)...)
		if edit := change[release.Binding.Rel]; edit != nil {
			edit(&snapshot)
		}
		row, err := NewPoolRow(release, poolRuntime, snapshot)
		require.NoError(t, err)
		rows = append(rows, row)
	}
	return rows
}

func TestNewPoolRow_BindsMembershipAndRuntimeChanges(t *testing.T) {
	_, releases := poolReplay(t)
	signed := releases[0]
	signed.LexicalRuntime = map[string]string{"go": "go1.26.0", "golang.org/x/text": "v0.40.0"}
	row, err := NewPoolRow(signed, poolRuntime, poolSnapshotOf("fw-a"))
	require.NoError(t, err)
	require.Equal(t, PoolRow{
		Version: 1, Release: activeRel,
		Bindings: map[string]PoolBinding{
			"dump":     {Size: signed.Dump.Size, SHA256: signed.Dump.SHA256},
			"identity": {Size: signed.Binding.Identity.Size, SHA256: signed.Binding.Identity.SHA256},
		},
		Membership:    []VersionKey{{Code: "fw-a", Version: "v1"}},
		RuntimeDeltas: []PoolRuntimeDelta{{Name: "go", Previous: "go1.26.0", Current: "go1.27.3"}},
		Snapshot:      poolSnapshotOf("fw-a"),
	}, row)
	raw, err := json.Marshal(row)
	require.NoError(t, err)
	decoded, err := DecodePoolRow(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, row, decoded)

	same, err := NewPoolRow(releases[2], poolRuntime, poolSnapshotOf("fw-a"))
	require.NoError(t, err)
	require.Equal(t, []PoolRuntimeDelta{}, same.RuntimeDeltas)
}

func TestNewPoolRow_RefusesUnreadableData(t *testing.T) {
	_, releases := poolReplay(t)
	released := func(value string) func(*ReplayRelease, *PoolSnapshot) {
		return func(_ *ReplayRelease, s *PoolSnapshot) { s.Versions[0].Released = value }
	}
	for _, tc := range []struct {
		name   string
		change func(*ReplayRelease, *PoolSnapshot)
		want   string
	}{
		{"open start date", released("-infinity"), ""},
		{"early date", released("-730485"), ""},
		{"infinity", released("infinity"), CodeBinding},
		{"calendar text", released("2099-01-01"), CodeBinding},
		{"no date", released(""), CodeBinding},
		{"another version", func(_ *ReplayRelease, s *PoolSnapshot) { *s = poolSnapshotOf("fw-b") }, CodeBinding},
		{"missing version", func(_ *ReplayRelease, s *PoolSnapshot) { *s = poolSnapshotOf() }, CodeBinding},
		{"extra version", func(_ *ReplayRelease, s *PoolSnapshot) { *s = poolSnapshotOf("fw-a", "fw-b") }, CodeBinding},
		{"malformed hash", func(_ *ReplayRelease, s *PoolSnapshot) { s.Controls[0].Hash = "x" }, CodeEvidence},
		{"no runtime", func(r *ReplayRelease, _ *PoolSnapshot) { r.LexicalRuntime = nil }, CodeEvidence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release, snapshot := releases[0], poolSnapshotOf("fw-a")
			tc.change(&release, &snapshot)
			_, err := NewPoolRow(release, poolRuntime, snapshot)
			require.Equal(t, tc.want, Code(err))
		})
	}
}

func TestDecodePoolRow_CodesItsFailures(t *testing.T) {
	_, releases := poolReplay(t)
	row, err := NewPoolRow(releases[0], poolRuntime, poolSnapshotOf("fw-a"))
	require.NoError(t, err)
	raw, err := json.Marshal(row)
	require.NoError(t, err)
	for _, tc := range []struct{ name, raw, want string }{
		{"infinity", strings.Replace(string(raw), `"released":"36160"`, `"released":"infinity"`, 1), CodeBinding},
		{"not JSON", `{`, CodeEvidence},
		{"open shape", `{"invented":true}`, CodeEvidence},
		{"hash", strings.Replace(string(raw), strings.Repeat("a", 64), "x", 1), CodeEvidence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, decodeErr := DecodePoolRow(strings.NewReader(tc.raw))
			require.Equal(t, tc.want, Code(decodeErr))
		})
	}
}

func TestComparePoolRows_ComparesEveryRequiredEdge(t *testing.T) {
	f, releases := poolReplay(t)
	gates, err := ComparePoolRows(f, poolRows(t, releases, nil))
	require.NoError(t, err)
	var keys []string
	for _, gate := range gates {
		require.Equal(t, GateResult{Gate: "pools", Key: gate.Key, Pass: true}, gate)
		keys = append(keys, gate.Key)
	}
	require.Equal(t, []string{
		activeRel + ":20990111", twoRel + ":20990113",
		"20990111:20990112", "20990113:20990114",
		"20990111:20990113", "20990112:20990114",
	}, keys)
}

func TestComparePoolRows_ComparesEveryStrictInclusion(t *testing.T) {
	f := pairsFrozen()
	f.Pools = append(f.Pools, FrozenPool{Name: "eight", Baseline: FrozenPoolRelease{Rel: "20990115"}, Trial: FrozenPoolRelease{Rel: "20990116"}})
	var keys []string
	for _, edge := range poolEdges(f) {
		keys = append(keys, edge.key())
	}
	require.Subset(t, keys, []string{"20990111:20990115", "20990112:20990116", "20990113:20990115", "20990114:20990116"})
	require.Len(t, keys, 1+3+6)
}

func TestComparePoolRows_ReportsADifferenceAsAFailedGate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rel    string
		change func(*PoolSnapshot)
		want   map[string]string
	}{
		{"control of the signed release", activeRel, func(s *PoolSnapshot) { s.Controls[0].Hash = strings.Repeat("b", 64) }, map[string]string{activeRel + ":20990111": CodeControl}},
		{"vector bit under another runtime", twoRel, func(s *PoolSnapshot) { s.Chunks[0].VectorHash = strings.Repeat("b", 64) }, map[string]string{twoRel + ":20990113": CodeVector}},
		{"chunk of a trial", "20990114", func(s *PoolSnapshot) { s.Chunks[0].Hash = strings.Repeat("b", 64) }, map[string]string{"20990113:20990114": CodeChunk, "20990112:20990114": CodeChunk}},
		{"entrant row", "20990114", func(s *PoolSnapshot) { s.Controls[1].Hash = strings.Repeat("b", 64) }, map[string]string{"20990113:20990114": CodeControl}},
		{"gaps that contradict the mappings", "20990112", func(s *PoolSnapshot) { s.InvalidGaps = true }, map[string]string{"20990111:20990112": CodeMembership, "20990112:20990114": CodeMembership}},
		{"rows without an owner", activeRel, func(s *PoolSnapshot) { s.InvalidOwners = true }, map[string]string{activeRel + ":20990111": CodeMembership}},
		{"duplicate chunk", activeRel, func(s *PoolSnapshot) { s.Chunks = append(s.Chunks, s.Chunks[0]) }, map[string]string{activeRel + ":20990111": CodeChunk}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, releases := poolReplay(t)
			rows := poolRows(t, releases, map[string]func(*PoolSnapshot){tc.rel: tc.change})
			for i, row := range rows {
				raw, err := json.Marshal(row)
				require.NoError(t, err)
				rows[i], err = DecodePoolRow(bytes.NewReader(raw))
				require.NoError(t, err)
			}
			gates, err := ComparePoolRows(f, rows)
			require.NoError(t, err)
			require.Len(t, gates, 6)
			failed := map[string]string{}
			for _, gate := range gates {
				if !gate.Pass {
					failed[gate.Key] = gate.Reason
				}
			}
			require.Equal(t, tc.want, failed)
		})
	}
}

func TestComparePoolRows_RefusesAnIncompleteRoster(t *testing.T) {
	for name, change := range map[string]func([]PoolRow) []PoolRow{
		"missing": func(rows []PoolRow) []PoolRow { return rows[1:] },
		"extra": func(rows []PoolRow) []PoolRow {
			extra := rows[0]
			extra.Release = "20990120"
			return append(rows, extra)
		},
		"duplicate":  func(rows []PoolRow) []PoolRow { return append(rows[1:], rows[1]) },
		"membership": func(rows []PoolRow) []PoolRow { rows[0].Membership = rows[1].Membership; return rows },
		"signed dump": func(rows []PoolRow) []PoolRow {
			rows[0].Bindings["dump"] = PoolBinding{Size: 9, SHA256: hexDigest("other")}
			return rows
		},
		"recorded identity": func(rows []PoolRow) []PoolRow { delete(rows[1].Bindings, "identity"); return rows },
	} {
		t.Run(name, func(t *testing.T) {
			f, releases := poolReplay(t)
			gates, err := ComparePoolRows(f, change(poolRows(t, releases, nil)))
			require.Equal(t, CodeEvidence, Code(err))
			require.Nil(t, gates)
		})
	}
}

type failingPool struct{ err error }

func (p failingPool) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) { return nil, p.err }

func TestReadPoolRow_ReportsAnUnreadableDatabase(t *testing.T) {
	_, releases := poolReplay(t)
	_, err := ReadPoolRow(t.Context(), failingPool{errors.New("invented")}, parse.Default(), releases[0], poolRuntime)
	require.Equal(t, CodeRestore, Code(err))
	_, err = ReadPoolRow(t.Context(), failingPool{context.DeadlineExceeded}, parse.Default(), releases[0], poolRuntime)
	require.Equal(t, CodeRestore, Code(err))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = ReadPoolRow(ctx, failingPool{errors.New("invented")}, parse.Default(), releases[0], poolRuntime)
	require.Equal(t, CodeCancelled, Code(err))
}

package serve

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func navigationEngine(t testing.TB, controls ...*control) *Engine {
	t.Helper()
	e := testEngine()
	e.partitions = map[int64]*partition{}
	for _, v := range e.versions {
		e.partitions[v.id] = &partition{handle: v.handle, controls: map[int64]*control{}, citations: map[string]*control{}}
	}
	for i, c := range controls {
		c.id = int64(len(controls) - i)
		if c.versionID == 0 {
			c.versionID = 1
		}
		e.partitions[c.versionID].controls[c.id] = c
		e.partitions[c.versionID].citations[c.citation] = c
	}
	require.NoError(t, e.orderControls())
	return e
}

func navigationTree() []*control {
	return []*control{
		{citation: "S2", kind: "section", order: []int{9}},
		{citation: "S1", kind: "section", title: "Invented one", order: []int{1}},
		{citation: "S2.1", kind: "control", title: "Invented four", path: []string{"S2"}, order: []int{9, 10}},
		{citation: "S1.2", kind: "control", title: "Invented three", path: []string{"S1"}, order: []int{1, 5}},
		{citation: "S1.1", kind: "control", title: "Invented two", path: []string{"S1"}, order: []int{1, 2}},
		{citation: "S1.1.1", kind: "part", title: "Invented part", path: []string{"S1", "S1.1"}, order: []int{1, 2, 3}},
		{citation: "T1", kind: "section", title: "Invented other edition", versionID: 2, order: []int{1}},
	}
}

func TestNavigation_HeadNamesFrameworkAndNeighbors(t *testing.T) {
	e := navigationEngine(t, navigationTree()...)
	e.versions[0].info.Name = "Invented framework"
	entry := map[string]*Outline{
		"S1": {"S1", "section", "Invented one"}, "S1.1": {"S1.1", "control", "Invented two"},
		"S1.1.1": {"S1.1.1", "part", "Invented part"}, "S1.2": {"S1.2", "control", "Invented three"},
		"S2": {Citation: "S2", Kind: "section"}, "S2.1": {"S2.1", "control", "Invented four"},
	}
	order := []string{"S1", "S1.1", "S1.1.1", "S1.2", "S2", "S2.1"}
	for i, citation := range order {
		var previous, following *Outline
		if i > 0 {
			previous = entry[order[i-1]]
		}
		if i+1 < len(order) {
			following = entry[order[i+1]]
		}
		withheld := e.controlHead(e.versions[0], e.partitions[1].citations[citation], false)
		full := e.controlHead(e.versions[0], e.partitions[1].citations[citation], true)
		require.Equal(t, "Invented framework", withheld.FrameworkName)
		require.Equal(t, previous, withheld.Previous, citation)
		require.Equal(t, following, withheld.Following, citation)
		require.True(t, withheld.TextWithheld)
		require.False(t, full.TextWithheld)
		full.TextWithheld = true
		require.Equal(t, withheld, full)
	}
	single := e.controlHead(e.versions[1], e.partitions[2].citations["T1"], true)
	require.Nil(t, single.Previous)
	require.Nil(t, single.Following)
	raw, err := json.Marshal(e.controlHead(e.versions[0], e.partitions[1].citations["S1.2"], false))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"following":{"citation":"S2","kind":"section"}`)
}

func TestNavigation_OutlineIsDocumentOrderForEveryCaller(t *testing.T) {
	e := navigationEngine(t, navigationTree()...)
	want := []OutlineEntry{
		{Outline{"S1", "section", "Invented one"}, 0}, {Outline{"S1.1", "control", "Invented two"}, 1},
		{Outline{"S1.1.1", "part", "Invented part"}, 2}, {Outline{"S1.2", "control", "Invented three"}, 1},
		{Outline{Citation: "S2", Kind: "section"}, 0}, {Outline{"S2.1", "control", "Invented four"}, 1},
	}
	for _, caller := range []Caller{{}, fakeCaller(), fakeCaller("fw-gamma"), fakeCaller("*")} {
		response, err := e.Outline(OutlineRequest{Handle: "fw:fw-alpha:2"}, caller)
		require.NoError(t, err)
		require.Equal(t, want, response.Entries)
		require.Equal(t, e.release, response.Release)
		require.Equal(t, e.project(caller).version, response.AccessSetVersion)
	}
	raw, err := json.Marshal(want[4])
	require.NoError(t, err)
	require.JSONEq(t, `{"citation":"S2","kind":"section","depth":0}`, string(raw))
	response, err := e.Outline(OutlineRequest{Release: e.release, Handle: "fw:fw-alpha:2"}, Caller{AccessUnavailable: true})
	require.NoError(t, err)
	require.True(t, response.AccessUnavailable)
}

func TestNavigation_OutlineErrors(t *testing.T) {
	e := navigationEngine(t, navigationTree()...)
	for _, tc := range []struct {
		request OutlineRequest
		want    error
	}{
		{OutlineRequest{}, ErrInvalidHandle},
		{OutlineRequest{Handle: "bad"}, ErrInvalidHandle},
		{OutlineRequest{Handle: "fw:fw-alpha:2#S1"}, ErrInvalidHandle},
		{OutlineRequest{Handle: "fw:fw-alpha:99"}, ErrNotFound},
		{OutlineRequest{Handle: "fw:fw-alpha:2", Release: "20990102"}, ErrReleaseExpired},
	} {
		response, err := e.Outline(tc.request, fakeCaller())
		require.ErrorIs(t, err, tc.want, tc.request.Handle)
		require.Empty(t, response.Entries)
	}
}

func TestNavigation_OrderCountsAgainstPartitionMemory(t *testing.T) {
	e := navigationEngine(t)
	before := e.partitionBytes
	e.partitions[1].controls[1] = &control{id: 1, versionID: 1, order: []int{1}}
	require.NoError(t, e.orderControls())
	require.Greater(t, e.partitionBytes, before)
	e.partitionLimit = e.partitionBytes
	require.ErrorIs(t, e.orderControls(), ErrUnavailable)
}

func BenchmarkNavigation_LargestEditionOutline(b *testing.B) {
	var controls []*control
	for i := range 1216 {
		c := &control{citation: fmt.Sprintf("AA-%d(%d)", i/8+1, i%8), kind: "control", title: "Invented safeguard title of a usual length", order: []int{i/8*8 + 1}}
		if i%8 > 0 {
			c.path, c.order = []string{fmt.Sprintf("AA-%d(0)", i/8+1)}, append(c.order, i+1)
		}
		controls = append(controls, c)
	}
	e := navigationEngine(b, controls...)
	b.ReportAllocs()
	for b.Loop() {
		response, err := e.Outline(OutlineRequest{Handle: "fw:fw-alpha:2"}, fakeCaller())
		if err != nil || len(response.Entries) != 1216 {
			b.Fatal("incomplete outline")
		}
	}
}

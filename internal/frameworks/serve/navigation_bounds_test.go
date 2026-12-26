package serve

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func widestHeadEngine(t *testing.T, title string) *Engine {
	t.Helper()
	citation := func(last string) string { return strings.Repeat("&", 63) + last }
	path := make([]string, 8)
	for i := range path {
		path[i] = citation(string(rune('0' + i)))
	}
	var controls []*control
	for i, last := range []string{"A", "B", "C"} {
		controls = append(controls, &control{
			citation: citation(last), kind: "point-of-focus", title: title, status: "withdrawn", path: path, order: []int{i + 1},
			lineage: Lineage{"fw:fw-alpha:1#" + strings.Repeat("%26", 64), "fw:fw-alpha:1#" + strings.Repeat("%26", 64)},
		})
	}
	e := navigationEngine(t, controls...)
	e.versions[0].info.Name = strings.Repeat("Invented ", 25)
	return e
}

func widestHeadSize(e *Engine) int {
	return serializedSize(ReadUnit{Kind: "head", Head: e.controlHead(e.versions[0], e.partitions[1].ordered[1], true)})
}

func TestNavigationBounds_ThreeTitlesFitOneUnit(t *testing.T) {
	others := widestHeadSize(widestHeadEngine(t, "x"))
	require.Equal(t, (retrieval.PartSize-others)/3/1000*1000, servedTitleMax)
	for name, title := range map[string]string{
		"plain":   strings.Repeat("x", servedTitleMax),
		"accents": strings.Repeat("ế", servedTitleMax),
		"escaped": strings.Repeat("<", servedTitleMax/6),
	} {
		e := widestHeadEngine(t, title)
		require.LessOrEqual(t, widestHeadSize(e), retrieval.PartSize, name)
		require.NoError(t, e.boundNavigation(), name)
		require.ErrorIs(t, widestHeadEngine(t, title+"x").boundNavigation(), ErrUnavailable, name)
	}
}

func TestNavigationBounds_OtherHeadFieldsCannotOverflowTheUnit(t *testing.T) {
	e := widestHeadEngine(t, "x")
	room := retrieval.PartSize - widestHeadSize(e)
	e.versions[0].info.Name += strings.Repeat("n", room)
	require.NoError(t, e.boundNavigation())
	e.versions[0].info.Name += "n"
	require.ErrorIs(t, e.boundNavigation(), ErrUnavailable)
}

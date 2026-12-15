package serve

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTerminal_PunctuationAndKindMatrix(t *testing.T) {
	e := testEngine()
	e.versions[0].aliases = []string{"Alpha Guide", "Guide"}
	e.versions[1].aliases = []string{"Alpha Guide"}
	e.versions[2].aliases = []string{"CIS GCP Foundation"}
	e.versions[2].cisBenchmark = true
	controls := map[int64]*control{
		10: {id: 10, versionID: 1, norm: "A.5.1", kind: "control"},
		20: {id: 20, versionID: 2, norm: "A.5.1", kind: "section"},
		30: {id: 30, versionID: 3, norm: "1", kind: "section"},
	}
	check := func(q string, want ...int64) {
		t.Helper()
		var ids []int64
		for _, hit := range e.terminalPins(q, controls) {
			ids = append(ids, hit.controlID)
		}
		require.Equal(t, want, ids, q)
	}
	for _, prefix := range []string{"", "Explain "} {
		for _, punct := range []string{"", "?", ".", "!"} {
			for _, kind := range []string{"", "control ", "section "} {
				q := prefix + "Alpha Guide " + kind + "A.5.1" + punct
				switch {
				case prefix == "" && punct != "":
					check(q)
				case kind == "control ":
					check(q, 10)
				case kind == "section ":
					check(q, 20)
				default:
					check(q, 10, 20)
				}
			}
		}
	}
	check("CIS GCP Foundation 1.")
	check("Explain CIS GCP Foundation 1.", 30)
	check("Explain CIS GCP Foundation 01.")
	check("Explain CIS GCP Foundation 1.0.")
	check("Explain CIS GCP Foundation 1.\t")
	check("  Explain: FW-ALPHA   control  A.5.1!  ", 10)
	check("  alpha guide   SECTION   a.5.1 ", 20)
	check("Explain fw-alpha A.5.1?", 10, 20)
	for _, prefix := range []string{"123 ", "!!! ", "  123   ", "  #$%   "} {
		for _, punctuation := range []string{"", "?", ".", "!"} {
			check(prefix + "fw-alpha control A.5.1" + punctuation)
			check(prefix + "fw-alpha A.5.1" + punctuation)
		}
	}
	check("   fw-alpha control A.5.1", 10)
	check("Explain FW-ALPHA A.5.1!", 10, 20)
	for _, q := range []string{"Explain fw-alpha wrong A.5.1?", "Explain FW-ALPHA and Alpha Guide A.5.1?", "Explain FW-BETA Alpha Guide A.5.1?", "Explain fw-alpha A.5.1.9?", "Explain fw-alpha A.5.1??", "Explain fw-alpha\tA.5.1?", "Explain fw-alpha control\tA.5.1?", "Explain fw-alpha control A.5.1 extra", "Explain xfw-alpha A.5.1?", "Explain _fw-alpha A.5.1?", "Explain -fw-alpha A.5.1?", "Explain 2fw-alpha A.5.1?", "Explain Áfw-alpha A.5.1?", "123 fw-alpha A.5.1?", " fw-alpha A.5.1?"} {
		check(q)
	}
	e.versions[2].aliases = []string{"Long Alpha Guide"}
	require.Empty(t, e.terminalPins("Explain Long Alpha Guide A.5.1?", map[int64]*control{10: controls[10]}))
	e.versions[2].aliases = []string{"Alpha Guide"}
	check("Explain Alpha Guide A.5.1?")
	e.versions[2].aliases = nil
	controls[11] = &control{id: 11, versionID: 1, norm: "CONTROLA.5.1", kind: "control"}
	check("Explain Alpha Guide control A.5.1?")
	delete(controls, 11)
	controls[21] = &control{id: 21, versionID: 2, norm: "A.5.1?", kind: "control"}
	check("Explain Alpha Guide A.5.1?")
	require.Len(t, e.terminalPins("Explain Alpha Guide A.5.1?", map[int64]*control{10: controls[10]}), 1)
}

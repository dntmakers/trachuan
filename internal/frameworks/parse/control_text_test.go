package parse

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestControlTextFits_CountsBytesOfEveryPart(t *testing.T) {
	require.Equal(t, 2_000_000, MaxControlTextBytes)
	title, body := strings.Repeat("é", 100_000), strings.Repeat("a", 600_000)
	notes := []string{strings.Repeat("é", 300_000), "", strings.Repeat("b", 299_999)}
	tables := []string{strings.Repeat("c", 300_000), "c"}
	require.True(t, ControlTextFits(title, body, notes, tables))
	require.False(t, ControlTextFits(title+"a", body, notes, tables))
	require.False(t, ControlTextFits(title, body+"a", notes, tables))
	require.False(t, ControlTextFits(title, body, append(notes, "a"), tables))
	require.False(t, ControlTextFits(title, body, notes, append(tables, "a")))
	require.True(t, ControlTextFits("", strings.Repeat("é", 1_000_000), nil, nil))
	require.True(t, ControlTextFits("", "", make([]string, 1_000_000), make([]string, 1_000_000)))
	require.False(t, ControlTextFits("", "", make([]string, 1_000_000), make([]string, 1_000_001)))
}

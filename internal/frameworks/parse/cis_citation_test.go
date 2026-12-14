package parse

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_Citation(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{"1", true}, {"1.10.2", true}, {strings.Repeat("9", 64), true},
		{"", false}, {"0", false}, {"01.1", false}, {"1.0", false},
		{"1.", false}, {".1", false}, {"1..1", false}, {"1 .1", false},
		{"1.١", false}, {strings.Repeat("9", 65), false},
	} {
		t.Run(tc.value, func(t *testing.T) { require.Equal(t, tc.valid, ValidCISBenchmarkCitation(tc.value)) })
	}
}

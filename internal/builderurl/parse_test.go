package builderurl

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParse_AcceptsCanonical(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want Parts
	}{
		{"postgres://u:p@127.0.0.1:5432/db?sslmode=disable", Parts{"127.0.0.1", 5432, "u", "p", "db", "disable"}},
		{"postgres://u:@localhost:5433/db?sslmode=prefer", Parts{"localhost", 5433, "u", "", "db", "prefer"}},
		{"postgres://u:p@[::1]:5432/db?sslmode=verify-full", Parts{"::1", 5432, "u", "p", "db", "verify-full"}},
		{"postgres://u:p@/db?host=%2Fprivate%2Ftmp&port=5432&sslmode=disable", Parts{"/private/tmp", 5432, "u", "p", "db", "disable"}},
	} {
		got, err := Parse(tc.raw)
		require.NoError(t, err, tc.raw)
		require.Equal(t, tc.want, got, tc.raw)
	}
}

func TestParse_RefusesNonCanonical(t *testing.T) {
	for _, raw := range []string{
		"postgresql://u:p@127.0.0.1:5432/db?sslmode=disable",
		"postgres://u:p@127.0.0.1/db?sslmode=disable",
		"postgres://127.0.0.1:5432/db?sslmode=disable",
		"postgres://u@127.0.0.1:5432/db?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/a/b?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/db",
		"postgres://u:p@127.0.0.1:5432/db?sslmode=bogus",
		"postgres://u:p@127.0.0.1:5432,127.0.0.1:5433/db?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/db?host=127.0.0.2&sslmode=disable",
		"postgres://u:p@/db?host=127.0.0.1&port=5432&sslmode=disable",
		"postgres://u:p@/db?host=%2Fa%2C%2Fb&port=5432&sslmode=disable",
		"postgres://u:p@/db?host=%2Fprivate%2Ftmp&sslmode=disable",
		"postgres://u:p@127.0.0.1:0/db?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/db?sslmode=disable&service=x",
		"postgres://u:p@127.0.0.1:5432/db?sslmode=disable&passfile=%2Ftmp%2Fp",
		"postgres://u:p@127.0.0.1:5432/db?sslmode=disable&user=other",
		"postgres://u:p@127.0.0.1:5432/db?sslmode=disable&application_name=x",
		"postgres://u:p@127.0.0.1:05432/db?sslmode=disable",
	} {
		_, err := Parse(raw)
		require.Error(t, err, raw)
	}
}

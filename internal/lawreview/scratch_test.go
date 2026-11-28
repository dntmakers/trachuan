package lawreview

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestScratchNameConflict_SQLStates(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&pgconn.PgError{Code: "42P04"}, true},
		{&pgconn.PgError{Code: "23505"}, true},
		{&pgconn.PgError{Code: "42501"}, false},
		{errors.New("failed"), false},
	} {
		if got := scratchNameConflict(tc.err); got != tc.want {
			t.Errorf("%v: got %v", tc.err, got)
		}
	}
}

package retrieval

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type versionSetTx struct{ pgx.Tx }

func (versionSetTx) QueryRow(context.Context, string, ...any) pgx.Row { return versionSetRow{} }

type versionSetRow struct{}

func (versionSetRow) Scan(dest ...any) error {
	*dest[0].(*int) = 3
	country, release, predecessor, identity, digest := "vn", "20991110", "20991109", strings.Repeat("a", 64), strings.Repeat("b", 64)
	*dest[1].(**string), *dest[2].(**string) = &country, &release
	*dest[3].(**string), *dest[4].(**string) = &predecessor, &identity
	*dest[11].(**string), *dest[12].(*int), *dest[13].(*bool) = &digest, 1, true
	return nil
}

func TestChangesSet_RejectsVersionThree(t *testing.T) {
	result, err := changesSet(context.Background(), versionSetTx{}, ChangesResult{Country: "vn", Release: "20991110"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("version 3 returned %+v, error %v", result, err)
	}
}

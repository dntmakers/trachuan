package corpusdb

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/releasechanges"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type versionWriteTx struct{ pgx.Tx }

func (versionWriteTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func TestWriteReleaseChanges_RejectsVersionThree(t *testing.T) {
	header := releasechanges.Header{Version: 3, Country: "vn", Release: "r"}
	if err := WriteReleaseChanges(context.Background(), versionWriteTx{}, header, nil); err == nil {
		t.Error("accepted version 3")
	}
	_, err := WriteReleaseChangesStream(context.Background(), versionWriteTx{}, header, func(func(releasechanges.Row) error) error { return nil })
	if err == nil {
		t.Fatal("stream accepted version 3")
	}
}

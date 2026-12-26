package build

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

type lineageStatement struct {
	sql  string
	args []any
}

type lineageTx struct {
	pgx.Tx
	statements []lineageStatement
}

func (tx *lineageTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tx.statements = append(tx.statements, lineageStatement{sql, args})
	return pgconn.CommandTag{}, nil
}

func TestLoadAmendment_ResolvesBaseIdentities(t *testing.T) {
	date := "2024-01-01"
	base := registry.Framework{Code: "alpha", Version: "1", Name: "Alpha", Publisher: "Example", Released: &date}
	amendment := base
	amendment.Version = "2"
	amendment.Amends = "1"
	citation := "4.1"
	d := databaseInputs{
		steps:    map[string]stepProvenance{"parse": {Recipe: recipe{Version: 5}}},
		versions: []registry.Framework{amendment, base},
		controls: []Control{
			{Code: "alpha", Version: "1", Citation: citation, Kind: "clause"},
			{Code: "alpha", Version: "2", Citation: citation, Kind: "amendment", Amends: &citation},
		},
	}
	ids := databaseIDs{versions: map[string]int64{}, controls: map[relate.Key]int64{}}
	tx := &lineageTx{}
	_, err := loadVersions(context.Background(), tx, d, &ids)
	require.NoError(t, err)
	require.NoError(t, loadControls(context.Background(), tx, d, &ids))
	var versions, controls []lineageStatement
	for _, statement := range tx.statements {
		if strings.HasPrefix(statement.sql, "INSERT INTO framework_version") {
			versions = append(versions, statement)
		}
		if strings.HasPrefix(statement.sql, "UPDATE control SET") {
			controls = append(controls, statement)
		}
	}
	require.Len(t, versions, 2)
	require.Equal(t, "1", versions[0].args[2])
	require.Equal(t, ids.versions[versionKey("alpha", "1")], versions[1].args[9])
	require.Len(t, controls, 2)
	require.Equal(t, ids.controls[relate.Key{Code: "alpha", Version: "1", Citation: citation}], controls[1].args[3])
}

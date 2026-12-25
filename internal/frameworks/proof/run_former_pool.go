//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
)

var errFormerPool = codedSentinel{message: "restored edition metadata unusable", code: CodeBinding}

func ReadFormerPool(ctx context.Context, db PoolDatabase, table parse.Table, rel string) (FormerPoolIdentity, error) {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return FormerPoolIdentity{}, restoredFailure(ctx, err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	row, err := releaserow.Read(ctx, tx, table, releaserow.Evaluation)
	if err != nil {
		return FormerPoolIdentity{}, restoredMismatch(ctx, tx, err)
	}
	if row.Rel != rel {
		return FormerPoolIdentity{}, errFormerPool
	}
	versions, err := readFormerVersions(ctx, tx)
	if err != nil {
		return FormerPoolIdentity{}, err
	}
	if err = bindFormerBenchmarks(versions, row.Recipes[1], table); err != nil {
		return FormerPoolIdentity{}, err
	}
	if err = readFormerControls(ctx, tx, versions); err != nil {
		return FormerPoolIdentity{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return FormerPoolIdentity{}, restoredFailure(ctx, err)
	}
	return FormerPoolIdentity{Release: rel, Versions: versions}, nil
}

func readFormerVersions(ctx context.Context, tx pgx.Tx) ([]FormerVersionIdentity, error) {
	rows, err := tx.Query(ctx, `SELECT v.framework_code,v.version,v.access,CASE WHEN v.released<>'-infinity'::date THEN to_jsonb(v.released)#>>'{}' END,v.ordinal,f.aliases
 FROM framework_version v JOIN framework f ON f.code=v.framework_code ORDER BY v.framework_code COLLATE "C",v.version COLLATE "C"`)
	if err != nil {
		return nil, restoredFailure(ctx, err)
	}
	defer rows.Close()
	versions := []FormerVersionIdentity{}
	for rows.Next() {
		v := FormerVersionIdentity{Controls: []FormerControlIdentity{}}
		if err = rows.Scan(&v.Code, &v.Version, &v.Access, &v.Released, &v.Ordinal, &v.Aliases); err != nil {
			return nil, restoredFailure(ctx, err)
		}
		if v.Released != nil {
			if _, err = time.Parse(time.DateOnly, *v.Released); err != nil {
				return nil, errFormerPool
			}
		}
		v.Handle = "fw:" + v.Code + ":" + v.Version
		versions = append(versions, v)
	}
	if err = rows.Err(); err != nil {
		return nil, restoredFailure(ctx, err)
	}
	return versions, nil
}

func bindFormerBenchmarks(versions []FormerVersionIdentity, raw []byte, table parse.Table) error {
	var recipe struct {
		Parameters struct {
			Parsers []steprecipe.Binding `json:"parsers"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &recipe); err != nil {
		return errors.Join(errFormerPool, err)
	}
	bound := map[string]bool{}
	for _, binding := range recipe.Parameters.Parsers {
		entry, ok := table.Requirements(binding.ID)
		if !ok {
			return errFormerPool
		}
		if entry.CitationScheme == "cis-benchmark" {
			bound[binding.ID] = true
		}
	}
	for i, v := range versions {
		id, _, known, err := table.CISBenchmarkEdition(v.Code, v.Version)
		if err != nil {
			return errors.Join(errFormerPool, err)
		}
		if !known {
			continue
		}
		if !bound[id] {
			return errFormerPool
		}
		delete(bound, id)
		versions[i].CISBenchmark = true
	}
	if len(bound) > 0 {
		return errFormerPool
	}
	return nil
}

func readFormerControls(ctx context.Context, tx pgx.Tx, versions []FormerVersionIdentity) error {
	at := make(map[string]int, len(versions))
	for i, v := range versions {
		at[v.Handle] = i
	}
	rows, err := tx.Query(ctx, `SELECT 'fw:'||v.framework_code||':'||v.version,c.citation,c.citation_norm FROM control c JOIN framework_version v ON v.id=c.version_id ORDER BY c.citation COLLATE "C"`)
	if err != nil {
		return restoredFailure(ctx, err)
	}
	defer rows.Close()
	for rows.Next() {
		var version, citation, norm string
		if err = rows.Scan(&version, &citation, &norm); err != nil {
			return restoredFailure(ctx, err)
		}
		v := &versions[at[version]]
		v.Controls = append(v.Controls, FormerControlIdentity{Handle: version + "#" + businesskey.EncodeCitation(citation), Norm: norm})
	}
	if err = rows.Err(); err != nil {
		return restoredFailure(ctx, err)
	}
	return nil
}

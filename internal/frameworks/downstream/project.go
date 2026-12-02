package downstream

import (
	"context"
	"errors"
	"fmt"
	"slices"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func hideProjectErr(ctx context.Context, operation string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errors.New(operation)
}

func Project(ctx context.Context, tx pgx.Tx, rel string) (Identity, error) {
	if err := checkRelease(ctx, tx, rel); err != nil {
		return Identity{}, err
	}
	versions, versionAccess, freeCount, licensedCount, err := projectVersions(ctx, tx)
	if err != nil {
		return Identity{}, err
	}
	lawBasis, err := projectLawBasis(ctx, tx)
	if err != nil {
		return Identity{}, err
	}
	var controls []ControlRecord
	if licensedCount > 0 {
		licensedControls, licErr := projectLicensedControls(ctx, tx, versionAccess)
		if licErr != nil {
			return Identity{}, licErr
		}
		controls = append(controls, licensedControls...)
	}
	if freeCount > 0 {
		freeControls, freeErr := projectFreeControls(ctx, tx, versionAccess)
		if freeErr != nil {
			return Identity{}, freeErr
		}
		controls = append(controls, freeControls...)
	}
	slices.SortFunc(controls, func(a, b ControlRecord) int { return compareControlKey(a.ID, b.ID) })

	edges, edgeIndex, err := projectEdges(ctx, tx)
	if err != nil {
		return Identity{}, err
	}
	if len(edges) > 0 {
		if err = attachFreeEdgeEvidence(ctx, tx, edges, edgeIndex, versionAccess); err != nil {
			return Identity{}, err
		}
		if err = attachLawEdgeEvidence(ctx, tx, edges, edgeIndex); err != nil {
			return Identity{}, err
		}
	}
	slices.SortFunc(edges, compareEdgeRecord)

	id := Identity{
		Header: IdentityHeader{
			Version:  FormatVersion,
			Rel:      rel,
			LawBasis: lawBasis,
		},
		Versions: versions,
		Controls: controls,
		Edges:    edges,
	}
	if err = ValidateIdentity(id); err != nil {
		return Identity{}, fmt.Errorf("validate projected identity: %w", err)
	}
	return id, nil
}

func checkRelease(ctx context.Context, tx pgx.Tx, rel string) error {
	if tx == nil {
		return errors.New("nil transaction")
	}
	if !validFrameworksRel(rel) {
		return errors.New("invalid expected rel")
	}
	rows, err := tx.Query(ctx, releaseCheckSQL)
	if err != nil {
		return hideProjectErr(ctx, "query release", err)
	}
	defer rows.Close()

	var count int
	for rows.Next() {
		var singleton, sealed bool
		var kind, gotRel string
		var schemaVersion int
		if scanErr := rows.Scan(&singleton, &kind, &gotRel, &schemaVersion, &sealed); scanErr != nil {
			return hideProjectErr(ctx, "scan release", scanErr)
		}
		count++
		if count > 1 {
			return errors.New("multiple release rows")
		}
		if !singleton {
			return errors.New("release row is not singleton")
		}
		if kind != "frameworks" {
			return errors.New("unexpected release kind")
		}
		if gotRel != rel {
			return errors.New("release rel mismatch")
		}
		if schemaVersion != requiredSchemaVersion {
			return errors.New("unsupported schema version")
		}
		if !sealed {
			return errors.New("release versions are not sealed")
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return hideProjectErr(ctx, "read release rows", rowsErr)
	}
	if count != 1 {
		return errors.New("missing release row")
	}
	if err = schema.CheckSchema(ctx, tx, requiredSchemaVersion); err != nil {
		return hideProjectErr(ctx, "verify schema version 2", err)
	}
	return nil
}

func projectLawBasis(ctx context.Context, tx pgx.Tx) (map[string]string, error) {
	rows, err := tx.Query(ctx, lawBasisSQL)
	if err != nil {
		return nil, hideProjectErr(ctx, "query law basis", err)
	}
	defer rows.Close()

	basis := map[string]string{}
	for rows.Next() {
		var country, lawRel string
		if scanErr := rows.Scan(&country, &lawRel); scanErr != nil {
			return nil, hideProjectErr(ctx, "scan law basis", scanErr)
		}
		basis[country] = lawRel
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, hideProjectErr(ctx, "read law basis rows", rowsErr)
	}
	return basis, nil
}

func decodeReleasedDate(d pgtype.Date) (*string, error) {
	if !d.Valid {
		return nil, errors.New("missing version released date")
	}
	switch d.InfinityModifier {
	case pgtype.NegativeInfinity:
		return nil, nil
	case pgtype.Finite:
		year := d.Time.Year()
		if year < 1 || year > 9999 {
			return nil, errors.New("invalid version released date")
		}
		formatted := d.Time.Format("2006-01-02")
		if !validDate(formatted) {
			return nil, errors.New("invalid version released date")
		}
		return &formatted, nil
	default:
		return nil, errors.New("invalid version released date")
	}
}

func resolveVersionLink(id *int64, code, version *string, label string) (*VersionKey, error) {
	if id == nil {
		return nil, nil
	}
	if code == nil || version == nil {
		return nil, errors.New("unresolved version " + label + " link")
	}
	return &VersionKey{Code: *code, Version: *version}, nil
}

func projectVersions(ctx context.Context, tx pgx.Tx) ([]VersionRecord, map[VersionKey]string, int, int, error) {
	rows, err := tx.Query(ctx, versionsSQL)
	if err != nil {
		return nil, nil, 0, 0, hideProjectErr(ctx, "query versions", err)
	}
	defer rows.Close()

	var versions []VersionRecord
	accessByKey := map[VersionKey]string{}
	var freeCount, licensedCount int

	for rows.Next() {
		var rec VersionRecord
		var released pgtype.Date
		var supID, amID *int64
		var supCode, supVer, amCode, amVer *string
		if scanErr := rows.Scan(
			&rec.ID.Code, &rec.ID.Version, &rec.Name, &rec.Publisher, &rec.Language, &released,
			&rec.Ordinal, &rec.Access, &rec.LicenceKind, &rec.LicenceURL,
			&supID, &supCode, &supVer,
			&amID, &amCode, &amVer,
		); scanErr != nil {
			return nil, nil, 0, 0, hideProjectErr(ctx, "scan version", scanErr)
		}
		if !validAccess(rec.Access) {
			return nil, nil, 0, 0, errors.New("invalid version access")
		}
		relPtr, relErr := decodeReleasedDate(released)
		if relErr != nil {
			return nil, nil, 0, 0, relErr
		}
		rec.Released = relPtr

		supKey, supErr := resolveVersionLink(supID, supCode, supVer, "supersedes")
		if supErr != nil {
			return nil, nil, 0, 0, supErr
		}
		rec.Supersedes = supKey

		amKey, amErr := resolveVersionLink(amID, amCode, amVer, "amends")
		if amErr != nil {
			return nil, nil, 0, 0, amErr
		}
		rec.Amends = amKey

		if rec.Access == AccessFree {
			freeCount++
		} else {
			licensedCount++
		}
		accessByKey[rec.ID] = rec.Access
		versions = append(versions, rec)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, nil, 0, 0, hideProjectErr(ctx, "read version rows", rowsErr)
	}
	slices.SortFunc(versions, func(a, b VersionRecord) int { return compareVersionKey(a.ID, b.ID) })
	return versions, accessByKey, freeCount, licensedCount, nil
}

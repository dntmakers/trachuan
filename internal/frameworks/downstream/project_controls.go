package downstream

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func resolveControlLink(id *int64, code, version, citation *string, label string) (*ControlKey, error) {
	if id == nil {
		return nil, nil
	}
	if code == nil || version == nil || citation == nil {
		return nil, errors.New("unresolved control " + label + " link")
	}
	return &ControlKey{Code: *code, Version: *version, Citation: *citation}, nil
}

func buildControlBase(
	code, version, citation, kind string, ordinal int, status, title string,
	parentID *int64, parentCitation *string,
	supID *int64, supCode, supVer, supCit *string,
	amID *int64, amCode, amVer, amCit *string,
) (ControlRecord, error) {
	var parent *ControlKey
	if parentID != nil {
		if parentCitation == nil {
			return ControlRecord{}, errors.New("unresolved control parent link")
		}
		parent = &ControlKey{Code: code, Version: version, Citation: *parentCitation}
	}
	supKey, err := resolveControlLink(supID, supCode, supVer, supCit, "supersedes")
	if err != nil {
		return ControlRecord{}, err
	}
	amKey, err := resolveControlLink(amID, amCode, amVer, amCit, "amends")
	if err != nil {
		return ControlRecord{}, err
	}
	return ControlRecord{
		ID:          ControlKey{Code: code, Version: version, Citation: citation},
		ControlKind: kind,
		Parent:      parent,
		Ordinal:     ordinal,
		Status:      status,
		Title:       ControlTitle{Value: title, Terms: TitleTermsPending},
		Supersedes:  supKey,
		Amends:      amKey,
	}, nil
}

func projectLicensedControls(ctx context.Context, tx pgx.Tx, versionAccess map[VersionKey]string) ([]ControlRecord, error) {
	rows, err := tx.Query(ctx, licensedControlsSQL)
	if err != nil {
		return nil, hideProjectErr(ctx, "query licensed controls", err)
	}
	defer rows.Close()

	var controls []ControlRecord
	for rows.Next() {
		var code, version, citation, kind, status, title string
		var ordinal int
		var parentID, supID, amID *int64
		var parentCit, supCode, supVer, supCit, amCode, amVer, amCit *string
		if scanErr := rows.Scan(
			&code, &version, &citation, &kind, &ordinal, &status, &title,
			&parentID, &parentCit,
			&supID, &supCode, &supVer, &supCit,
			&amID, &amCode, &amVer, &amCit,
		); scanErr != nil {
			return nil, hideProjectErr(ctx, "scan licensed control", scanErr)
		}
		if versionAccess[VersionKey{Code: code, Version: version}] != AccessLicensed {
			return nil, errors.New("licensed control query returned non-licensed version")
		}
		rec, buildErr := buildControlBase(
			code, version, citation, kind, ordinal, status, title,
			parentID, parentCit,
			supID, supCode, supVer, supCit,
			amID, amCode, amVer, amCit,
		)
		if buildErr != nil {
			return nil, buildErr
		}
		controls = append(controls, rec)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, hideProjectErr(ctx, "read licensed control rows", rowsErr)
	}
	return controls, nil
}

func projectFreeControls(ctx context.Context, tx pgx.Tx, versionAccess map[VersionKey]string) ([]ControlRecord, error) {
	rows, err := tx.Query(ctx, freeControlsSQL)
	if err != nil {
		return nil, hideProjectErr(ctx, "query free controls", err)
	}
	defer rows.Close()

	var controls []ControlRecord
	for rows.Next() {
		var code, version, citation, kind, status, title string
		var ordinal int
		var parentID, supID, amID, textID *int64
		var parentCit, supCode, supVer, supCit, amCode, amVer, amCit *string
		var titleOriginal, body *string
		var notes, tables []string
		if scanErr := rows.Scan(
			&code, &version, &citation, &kind, &ordinal, &status, &title,
			&parentID, &parentCit,
			&supID, &supCode, &supVer, &supCit,
			&amID, &amCode, &amVer, &amCit,
			&textID, &titleOriginal, &body, &notes, &tables,
		); scanErr != nil {
			return nil, hideProjectErr(ctx, "scan free control", scanErr)
		}
		if versionAccess[VersionKey{Code: code, Version: version}] != AccessFree {
			return nil, errors.New("free control query returned non-free version")
		}
		if textID == nil || titleOriginal == nil || body == nil {
			return nil, errors.New("free control missing text")
		}
		if notes == nil {
			notes = []string{}
		}
		if tables == nil {
			tables = []string{}
		}
		rec, buildErr := buildControlBase(
			code, version, citation, kind, ordinal, status, title,
			parentID, parentCit,
			supID, supCode, supVer, supCit,
			amID, amCode, amVer, amCit,
		)
		if buildErr != nil {
			return nil, buildErr
		}
		rec.Text = &ControlText{
			TitleOriginal: *titleOriginal,
			Body:          *body,
			Notes:         notes,
			Tables:        tables,
		}
		controls = append(controls, rec)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, hideProjectErr(ctx, "read free control rows", rowsErr)
	}
	return controls, nil
}

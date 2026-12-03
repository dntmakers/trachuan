package build

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/jackc/pgx/v5"
)

type restoredVersion struct {
	id      int64
	code    string
	version string
	access  string
}

type restoredMappingRow struct {
	id             int64
	kind           string
	fromCode       string
	fromVersion    string
	fromCitation   string
	toCode         *string
	toVersion      *string
	toCitation     *string
	lawCountry     *string
	lawDocumentKey *string
	lawAnchor      *string
	relation       string
	source         string
	fromVersionID  *int64
	toVersionID    *int64
	resolved       bool
}

type restoredEvidenceRow struct {
	mappingID          int64
	kind               string
	evidence           string
	licensedVersionIDs []int64
	textSource         *string
}

type restoredLawBasis struct {
	country string
	rel     string
}

func verifyRestoredEdgesTx(ctx context.Context, tx pgx.Tx, d databaseInputs) (RestoredEdgesResult, error) {
	versionsByID, err := readRestoredVersions(ctx, tx)
	if err != nil {
		return RestoredEdgesResult{}, err
	}
	mappings, err := readRestoredMappings(ctx, tx)
	if err != nil {
		return RestoredEdgesResult{}, err
	}
	evidence, err := readRestoredEvidence(ctx, tx)
	if err != nil {
		return RestoredEdgesResult{}, err
	}
	basis, err := readRestoredLawBasis(ctx, tx)
	if err != nil {
		return RestoredEdgesResult{}, err
	}
	return compareRestoredEdges(d.edges, d.lawReleases, d.versions, d.controls, d.relateRecipeVersion(), mappings, evidence, basis, versionsByID)
}

func readRestoredVersions(ctx context.Context, tx pgx.Tx) (map[int64]restoredVersion, error) {
	rows, err := tx.Query(ctx, `SELECT id,framework_code,version,access FROM public.framework_version ORDER BY id`)
	if err != nil {
		return nil, hide("query restored versions", err)
	}
	defer rows.Close()
	versions := map[int64]restoredVersion{}
	for rows.Next() {
		var v restoredVersion
		if scanErr := rows.Scan(&v.id, &v.code, &v.version, &v.access); scanErr != nil {
			return nil, hide("scan restored versions", scanErr)
		}
		versions[v.id] = v
	}
	if err = rows.Err(); err != nil {
		return nil, hide("read restored versions", err)
	}
	return versions, nil
}

func readRestoredMappings(ctx context.Context, tx pgx.Tx) ([]restoredMappingRow, error) {
	rows, err := tx.Query(ctx, `SELECT id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,to_version_id,resolved FROM public.control_mapping ORDER BY id`)
	if err != nil {
		return nil, hide("query restored edges", err)
	}
	defer rows.Close()
	var out []restoredMappingRow
	for rows.Next() {
		var r restoredMappingRow
		if scanErr := rows.Scan(&r.id, &r.kind, &r.fromCode, &r.fromVersion, &r.fromCitation, &r.toCode, &r.toVersion, &r.toCitation, &r.lawCountry, &r.lawDocumentKey, &r.lawAnchor, &r.relation, &r.source, &r.fromVersionID, &r.toVersionID, &r.resolved); scanErr != nil {
			return nil, hide("scan restored edges", scanErr)
		}
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, hide("read restored edges", err)
	}
	return out, nil
}

func readRestoredEvidence(ctx context.Context, tx pgx.Tx) ([]restoredEvidenceRow, error) {
	rows, err := tx.Query(ctx, `SELECT mapping_id,kind,evidence,licensed_version_ids,text_source FROM public.mapping_evidence ORDER BY mapping_id`)
	if err != nil {
		return nil, hide("query restored edge evidence", err)
	}
	defer rows.Close()
	var out []restoredEvidenceRow
	for rows.Next() {
		var r restoredEvidenceRow
		if scanErr := rows.Scan(&r.mappingID, &r.kind, &r.evidence, &r.licensedVersionIDs, &r.textSource); scanErr != nil {
			return nil, hide("scan restored edge evidence", scanErr)
		}
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, hide("read restored edge evidence", err)
	}
	return out, nil
}

func readRestoredLawBasis(ctx context.Context, tx pgx.Tx) ([]restoredLawBasis, error) {
	rows, err := tx.Query(ctx, `SELECT country,rel FROM public.mapping_law_basis ORDER BY country COLLATE "C"`)
	if err != nil {
		return nil, hide("query restored law basis", err)
	}
	defer rows.Close()
	var out []restoredLawBasis
	for rows.Next() {
		var r restoredLawBasis
		if scanErr := rows.Scan(&r.country, &r.rel); scanErr != nil {
			return nil, hide("scan restored law basis", scanErr)
		}
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, hide("read restored law basis", err)
	}
	return out, nil
}

func restoredRowPublicKey(r restoredMappingRow) (relate.PublicKey, error) {
	switch r.kind {
	case "control_law":
		if r.toCode != nil || r.toVersion != nil || r.toCitation != nil || r.lawCountry == nil || r.lawDocumentKey == nil || r.lawAnchor == nil {
			return relate.PublicKey{}, staticEvaluationError("restored edge endpoint mismatch")
		}
		return relate.PublicKey{
			From:     relate.Key{Code: r.fromCode, Version: r.fromVersion, Citation: r.fromCitation},
			Law:      &relate.LawKey{Country: *r.lawCountry, Key: *r.lawDocumentKey, Anchor: *r.lawAnchor},
			Relation: r.relation,
			Source:   r.source,
		}, nil
	case "within_version", "cross_version":
		if r.toCode == nil || r.toVersion == nil || r.toCitation == nil || r.lawCountry != nil || r.lawDocumentKey != nil || r.lawAnchor != nil {
			return relate.PublicKey{}, staticEvaluationError("restored edge endpoint mismatch")
		}
		return relate.PublicKey{
			From:     relate.Key{Code: r.fromCode, Version: r.fromVersion, Citation: r.fromCitation},
			Control:  &relate.Key{Code: *r.toCode, Version: *r.toVersion, Citation: *r.toCitation},
			Relation: r.relation,
			Source:   r.source,
		}, nil
	default:
		return relate.PublicKey{}, staticEvaluationError("restored edge kind mismatch")
	}
}

func compareRestoredEdges(wantEdges []relate.TypedEdge, wantLaw []lawRelease, wantVersions []registry.Framework, wantControls []Control, relateVersion int, gotMappings []restoredMappingRow, gotEvidence []restoredEvidenceRow, gotBasis []restoredLawBasis, versionsByID map[int64]restoredVersion) (RestoredEdgesResult, error) {
	wantKeys := make([]string, len(wantEdges))
	for i, edge := range wantEdges {
		wantKeys[i] = publicKeyID(edge.PublicKey())
	}
	gotKeys := make([]string, len(gotMappings))
	mappingByID := make(map[int64]restoredMappingRow, len(gotMappings))
	for i, row := range gotMappings {
		if _, dup := mappingByID[row.id]; dup {
			return RestoredEdgesResult{}, staticEvaluationError("restored edges duplicate id")
		}
		mappingByID[row.id] = row
		pk, err := restoredRowPublicKey(row)
		if err != nil {
			return RestoredEdgesResult{}, err
		}
		gotKeys[i] = publicKeyID(pk)
	}
	err := compareOrderedKeys(gotKeys, wantKeys, keyCompareMessages{
		dupWant:  "restored edges duplicate expected key",
		dupGot:   "restored edges duplicate key",
		extra:    "restored edges extra key",
		missing:  "restored edges missing key",
		count:    "restored edges count mismatch",
		order:    "restored edges out of order",
		asStatic: true,
	})
	if err != nil {
		return RestoredEdgesResult{}, err
	}
	controlSet := make(map[relate.Key]bool, len(wantControls))
	for _, c := range wantControls {
		controlSet[relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}] = true
	}
	versionIDByKey := make(map[string]int64, len(versionsByID))
	for _, v := range versionsByID {
		versionIDByKey[versionKey(v.code, v.version)] = v.id
	}
	for _, v := range wantVersions {
		if _, ok := versionIDByKey[versionKey(v.Code, v.Version)]; !ok {
			return RestoredEdgesResult{}, staticEvaluationError("restored framework version missing")
		}
	}
	for _, c := range wantControls {
		if _, ok := versionIDByKey[versionKey(c.Code, c.Version)]; !ok {
			return RestoredEdgesResult{}, staticEvaluationError("restored framework version missing")
		}
	}
	controlPresent := func(k relate.Key) bool { return controlSet[k] }
	for i, wantEdge := range wantEdges {
		gotRow := gotMappings[i]
		wantKind := wantEdge.PublicKey().Kind()
		if gotRow.kind != wantKind || (wantEdge.Kind != "" && wantEdge.Kind != wantKind) {
			return RestoredEdgesResult{}, staticEvaluationError("restored edge kind mismatch")
		}
		if gotRow.resolved != wantEdge.Resolved {
			return RestoredEdgesResult{}, staticEvaluationError("restored edge resolved mismatch")
		}
		if err := checkRestoredVersionRefs(gotRow, wantEdge, wantKind, controlPresent, versionIDByKey, versionsByID); err != nil {
			return RestoredEdgesResult{}, err
		}
	}
	if err := compareRestoredEvidence(wantEdges, wantVersions, relateVersion, gotMappings, gotEvidence, mappingByID, versionsByID); err != nil {
		return RestoredEdgesResult{}, err
	}
	if err := compareRestoredLawBasis(wantLaw, gotMappings, gotBasis); err != nil {
		return RestoredEdgesResult{}, err
	}
	return RestoredEdgesResult{
		EdgeCount:     len(gotMappings),
		EvidenceCount: len(gotEvidence),
		LawBasisCount: len(gotBasis),
		Pass:          true,
	}, nil
}

func checkRestoredVersionRefs(row restoredMappingRow, wantEdge relate.TypedEdge, wantKind string, controlPresent func(relate.Key) bool, versionIDByKey map[string]int64, versionsByID map[int64]restoredVersion) error {
	wantFrom := edgeVersionID(controlPresent, versionIDByKey, wantEdge.From)
	var wantTo *int64
	if wantKind == "control_law" {
		if !row.resolved || wantFrom == nil {
			return staticEvaluationError("restored edge version reference mismatch")
		}
	} else {
		if wantEdge.Control == nil {
			return staticEvaluationError("restored edge version reference mismatch")
		}
		wantTo = edgeVersionID(controlPresent, versionIDByKey, *wantEdge.Control)
		if row.resolved != (wantFrom != nil && wantTo != nil) {
			return staticEvaluationError("restored edge version reference mismatch")
		}
	}
	if !equalInt64Ptr(row.fromVersionID, wantFrom) || !equalInt64Ptr(row.toVersionID, wantTo) {
		return staticEvaluationError("restored edge version reference mismatch")
	}
	if row.fromVersionID != nil {
		v, ok := versionsByID[*row.fromVersionID]
		if !ok || v.code != row.fromCode || v.version != row.fromVersion {
			return staticEvaluationError("restored edge version reference mismatch")
		}
	}
	if row.toVersionID != nil {
		v, ok := versionsByID[*row.toVersionID]
		if !ok || row.toCode == nil || row.toVersion == nil || v.code != *row.toCode || v.version != *row.toVersion {
			return staticEvaluationError("restored edge version reference mismatch")
		}
	}
	return nil
}

func equalInt64Ptr(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

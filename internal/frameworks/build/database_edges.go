package build

import (
	"context"
	"fmt"
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/jackc/pgx/v5"
)

func edgeVersionID(controlPresent func(relate.Key) bool, versionIDs map[string]int64, key relate.Key) *int64 {
	if !controlPresent(key) {
		return nil
	}
	id, ok := versionIDs[versionKey(key.Code, key.Version)]
	if !ok {
		return nil
	}
	return &id
}

func edgeVersion(ids databaseIDs, key relate.Key) *int64 {
	return edgeVersionID(func(k relate.Key) bool { _, ok := ids.controls[k]; return ok }, ids.versions, key)
}

func evidenceSourceVersions(versions []registry.Framework, edge relate.TypedEdge) ([]string, error) {
	switch edge.Source {
	case "nist-olir":
		var owners []string
		for _, v := range versions {
			for _, file := range v.Files {
				if file.Role == "mapping workbook" && file.Parser == "nist-olir" {
					owners = append(owners, versionKey(v.Code, v.Version))
					break
				}
			}
		}
		if len(owners) == 0 {
			return nil, fmt.Errorf("unknown evidence source dependencies")
		}
		return owners, nil
	case "nist-oscal":
		for _, v := range versions {
			if v.Code == edge.From.Code && v.Version == edge.From.Version && v.Parser == "nist-oscal-800-53" {
				return []string{versionKey(v.Code, v.Version)}, nil
			}
		}
		return nil, fmt.Errorf("unknown evidence source dependencies")
	case "nist-csf-withdrawals", "nist-csf-references":
		for _, v := range versions {
			if v.Code == edge.From.Code && v.Version == edge.From.Version && v.Parser == "nist-csf-2-xlsx" {
				return []string{versionKey(v.Code, v.Version)}, nil
			}
		}
		return nil, fmt.Errorf("unknown evidence source dependencies")
	default:
		return nil, fmt.Errorf("unknown evidence source dependencies")
	}
}

func expectedEvidenceRequires(versions []registry.Framework, relateVersion int, edge relate.TypedEdge) ([]string, []string, error) {
	if edge.Evidence == nil {
		return nil, nil, fmt.Errorf("missing edge evidence")
	}
	kind := edge.PublicKey().Kind()
	if kind == "control_law" {
		if edge.Source != "reviewed-knowledge" {
			return nil, nil, fmt.Errorf("unknown evidence source dependencies")
		}
		if edge.Evidence.TextSource != nil {
			return nil, nil, fmt.Errorf("control_law evidence text_source must be null")
		}
		if len(edge.Evidence.Requires) != 0 {
			return nil, nil, fmt.Errorf("evidence dependency mismatch")
		}
		return []string{}, nil, nil
	}
	if edge.Control == nil {
		return nil, nil, fmt.Errorf("edge kind endpoint mismatch")
	}
	access := make(map[string]string, len(versions))
	for _, v := range versions {
		access[versionKey(v.Code, v.Version)] = v.Access
	}
	keys := []string{
		versionKey(edge.From.Code, edge.From.Version),
		versionKey(edge.Control.Code, edge.Control.Version),
	}
	if edge.Admission != "" || relateVersion >= 5 {
		if edge.Admission == "reviewed_key" {
			return nil, nil, fmt.Errorf("reviewed_key edge must not carry evidence")
		}
		sourceKeys, err := evidenceSourceVersions(versions, edge)
		if err != nil {
			return nil, nil, err
		}
		keys = append(keys, sourceKeys...)
	}
	sort.Strings(keys)
	keys = slices.Compact(keys)
	want := make([]string, 0, len(keys))
	for _, key := range keys {
		class, ok := access[key]
		if !ok {
			return nil, nil, fmt.Errorf("evidence version not in release")
		}
		if class != "free" && class != "licensed" {
			return nil, nil, fmt.Errorf("unknown evidence access")
		}
		if class == "licensed" {
			want = append(want, "fw:"+key)
		}
	}
	sort.Strings(want)
	want = slices.Compact(want)
	if !slices.Equal(want, edge.Evidence.Requires) {
		return nil, nil, fmt.Errorf("evidence dependency mismatch")
	}
	return want, keys, nil
}

func evidenceDependencies(d databaseInputs, ids databaseIDs, edge relate.TypedEdge) ([]int64, error) {
	want, keys, err := expectedEvidenceRequires(d.versions, d.relateRecipeVersion(), edge)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if _, err := requiredID(ids.versions, key); err != nil {
			return nil, fmt.Errorf("evidence version not loaded: %w", err)
		}
	}
	deps := make([]int64, 0, len(want))
	for _, handle := range want {
		id, err := requiredID(ids.versions, handle[3:])
		if err != nil {
			return nil, err
		}
		deps = append(deps, id)
	}
	slices.Sort(deps)
	return deps, nil
}

func loadLawBasis(ctx context.Context, tx pgx.Tx, d databaseInputs) (map[string]string, error) {
	releases := slices.Clone(d.lawReleases)
	sort.Slice(releases, func(i, j int) bool { return releases[i].Country < releases[j].Country })
	basis := make(map[string]string, len(releases))
	for _, entry := range releases {
		if !isCountryCode(entry.Country) || !isLawReleaseID(entry.Rel) {
			return nil, fmt.Errorf("invalid law basis release")
		}
		if _, exists := basis[entry.Country]; exists {
			return nil, fmt.Errorf("duplicate law basis country")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mapping_law_basis(country,rel) VALUES($1,$2)`, entry.Country, entry.Rel); err != nil {
			return nil, hide("load mapping law basis", err)
		}
		basis[entry.Country] = entry.Rel
	}
	return basis, nil
}

func loadEdges(ctx context.Context, tx pgx.Tx, d databaseInputs, ids databaseIDs) error {
	basis, err := loadLawBasis(ctx, tx, d)
	if err != nil {
		return err
	}
	for i, edge := range d.edges {
		id := i + 1
		kind := edge.PublicKey().Kind()
		if kind == "" || (edge.Kind != "" && edge.Kind != kind) {
			return fmt.Errorf("edge kind endpoint mismatch")
		}
		if kind == "control_law" {
			if _, ok := basis[edge.Law.Country]; !ok {
				return fmt.Errorf("law basis country not listed")
			}
			if !edge.Resolved {
				return fmt.Errorf("control_law edge must be resolved")
			}
			from := edgeVersion(ids, edge.From)
			if from == nil {
				return fmt.Errorf("control_law source control not loaded")
			}
			if _, execErr := tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,to_version_id,resolved) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULL,$12)`,
				id, kind, edge.From.Code, edge.From.Version, edge.From.Citation, edge.Law.Country, edge.Law.Key, edge.Law.Anchor, edge.Relation, edge.Source, from, edge.Resolved); execErr != nil {
				return hide("load mapping", execErr)
			}
			if edge.Evidence == nil || edge.Evidence.Value == "" {
				return fmt.Errorf("control_law edge requires evidence")
			}
			deps, depErr := evidenceDependencies(d, ids, edge)
			if depErr != nil {
				return depErr
			}
			if _, execErr := tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES($1,$2,$3,$4,$5)`, id, kind, edge.Evidence.Value, deps, nil); execErr != nil {
				return hide("load mapping evidence", execErr)
			}
			continue
		}
		from, to := edgeVersion(ids, edge.From), edgeVersion(ids, *edge.Control)
		if edge.Resolved != (from != nil && to != nil) {
			return fmt.Errorf("mapping resolution mismatch")
		}
		if _, execErr := tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			id, kind, edge.From.Code, edge.From.Version, edge.From.Citation, edge.Control.Code, edge.Control.Version, edge.Control.Citation, edge.Relation, edge.Source, from, to, edge.Resolved); execErr != nil {
			return hide("load mapping", execErr)
		}
		if edge.Evidence == nil {
			continue
		}
		if edge.Evidence.TextSource != nil && *edge.Evidence.TextSource != "ocr" && *edge.Evidence.TextSource != "ocr_agent_corrected" {
			return fmt.Errorf("invalid evidence text_source")
		}
		deps, depErr := evidenceDependencies(d, ids, edge)
		if depErr != nil {
			return depErr
		}
		if _, execErr := tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES($1,$2,$3,$4,$5)`, id, kind, edge.Evidence.Value, deps, edge.Evidence.TextSource); execErr != nil {
			return hide("load mapping evidence", execErr)
		}
	}
	return nil
}

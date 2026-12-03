package releasecheck

import (
	"context"
	"errors"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultMappingPageSize = 200

	edgeSourceVersionInvalidSQL = `SELECT EXISTS(
 SELECT 1 FROM public.control_mapping m
 WHERE NOT EXISTS(SELECT 1 FROM public.framework_version v WHERE v.framework_code=m.from_code AND v.version=m.from_version)
)`

	evidenceDependenciesInvalidSQL = `SELECT EXISTS(
 SELECT 1 FROM public.mapping_evidence e
 JOIN public.control_mapping m ON m.id=e.mapping_id
 WHERE coalesce(array_ndims(e.licensed_version_ids),1) <> 1
  OR array_position(e.licensed_version_ids,NULL) IS NOT NULL
  OR e.licensed_version_ids IS DISTINCT FROM ARRAY(SELECT DISTINCT v FROM unnest(e.licensed_version_ids) v ORDER BY v)
  OR EXISTS(
   SELECT 1 FROM unnest(e.licensed_version_ids) dep(id)
   WHERE NOT EXISTS(SELECT 1 FROM public.framework_version v WHERE v.id=dep.id AND v.access='licensed')
  )
  OR (m.to_code IS NOT NULL AND (
   NOT EXISTS(SELECT 1 FROM public.framework_version v WHERE v.framework_code=m.from_code AND v.version=m.from_version)
   OR NOT EXISTS(SELECT 1 FROM public.framework_version v WHERE v.framework_code=m.to_code AND v.version=m.to_version)
   OR EXISTS(
    SELECT 1 FROM public.framework_version v
    WHERE v.access='licensed'
     AND ((v.framework_code=m.from_code AND v.version=m.from_version)
      OR (v.framework_code=m.to_code AND v.version=m.to_version))
     AND NOT (v.id = ANY(e.licensed_version_ids))
   )
  ))
)`

	controlLawEvidenceInvalidSQL = `SELECT EXISTS(
 SELECT 1 FROM public.control_mapping m
 WHERE m.kind='control_law' AND (
  (SELECT count(*) FROM public.mapping_evidence e WHERE e.mapping_id=m.id) <> 1
  OR NOT EXISTS(
   SELECT 1 FROM public.mapping_evidence e
   WHERE e.mapping_id=m.id AND e.kind='control_law'
    AND e.licensed_version_ids='{}'::bigint[]
    AND e.text_source IS NULL
    AND e.evidence <> ''
  )
 )
)`

	smokeEdgeV1SQL = `SELECT m.from_code,m.from_version,m.from_citation,m.from_version_id IS NOT NULL,
 m.to_code,m.to_version,m.to_citation,m.to_version_id IS NOT NULL,
 EXISTS(SELECT 1 FROM public.framework_version fv WHERE fv.framework_code=m.to_code AND fv.version=m.to_version),
 m.relation,m.source,m.resolved
FROM public.control_mapping m
ORDER BY
 EXISTS(SELECT 1 FROM public.framework_version fv WHERE fv.framework_code=m.to_code AND fv.version=m.to_version) DESC,
 m.id ASC
LIMIT 1`

	smokeEdgeV2SQL = `SELECT m.from_code,m.from_version,m.from_citation,m.from_version_id IS NOT NULL,
 coalesce(m.to_code,''),coalesce(m.to_version,''),coalesce(m.to_citation,''),m.to_version_id IS NOT NULL,
 (m.to_code IS NOT NULL AND EXISTS(SELECT 1 FROM public.framework_version fv WHERE fv.framework_code=m.to_code AND fv.version=m.to_version)),
 coalesce(m.law_country,''),coalesce(m.law_document_key,''),coalesce(m.law_anchor,''),coalesce(lb.rel,''),
 m.relation,m.source,m.resolved
FROM public.control_mapping m
LEFT JOIN public.mapping_law_basis lb ON lb.country=m.law_country
WHERE m.kind=$1
ORDER BY
 (m.to_code IS NOT NULL AND EXISTS(SELECT 1 FROM public.framework_version fv WHERE fv.framework_code=m.to_code AND fv.version=m.to_version)) DESC,
 m.id ASC
LIMIT 1`
)

type mappingQuerier interface {
	Release() string
	Mappings(context.Context, serve.MappingsRequest, serve.Caller) (serve.MappingsResponse, error)
}

type storedSmokeEdge struct {
	kind           string
	fromCode       string
	fromVersion    string
	fromCitation   string
	fromResolved   bool
	toCode         string
	toVersion      string
	toCitation     string
	toResolved     bool
	toInRelease    bool
	lawCountry     string
	lawDocumentKey string
	lawAnchor      string
	lawRelease     string
	relation       string
	source         string
	resolved       bool
}

func (e storedSmokeEdge) fromHandle() string {
	return "fw:" + e.fromCode + ":" + e.fromVersion + "#" + businesskey.EncodeCitation(e.fromCitation)
}

func (e storedSmokeEdge) fromVersionHandle() string {
	return "fw:" + e.fromCode + ":" + e.fromVersion
}

func (e storedSmokeEdge) toVersionHandle() string {
	return "fw:" + e.toCode + ":" + e.toVersion
}

type smokeMappingTargets struct {
	edges    map[string]*storedSmokeEdge
	versions []string
}

func checkFrameworksEdgeIntegrity(ctx context.Context, db *pgxpool.Pool, schemaVersion int) error {
	var invalid bool
	if err := db.QueryRow(ctx, edgeSourceVersionInvalidSQL).Scan(&invalid); err != nil {
		return frameworksCheckFailure("edge source version", err)
	}
	if invalid {
		return frameworksCheckFailure("edge source version", serve.ErrUnavailable)
	}
	if err := db.QueryRow(ctx, evidenceDependenciesInvalidSQL).Scan(&invalid); err != nil {
		return frameworksCheckFailure("evidence dependencies", err)
	}
	if invalid {
		return frameworksCheckFailure("evidence dependencies", serve.ErrUnavailable)
	}
	if schemaVersion >= 2 {
		if err := db.QueryRow(ctx, controlLawEvidenceInvalidSQL).Scan(&invalid); err != nil {
			return frameworksCheckFailure("control law evidence", err)
		}
		if invalid {
			return frameworksCheckFailure("control law evidence", serve.ErrUnavailable)
		}
	}
	return nil
}

func loadSmokeMappingTargets(ctx context.Context, db *pgxpool.Pool, schemaVersion int) (smokeMappingTargets, error) {
	rows, err := db.Query(ctx, `SELECT 'fw:'||framework_code||':'||version FROM public.framework_version ORDER BY id LIMIT 2`)
	if err != nil {
		return smokeMappingTargets{}, err
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return smokeMappingTargets{}, err
	}
	if len(versions) == 0 {
		return smokeMappingTargets{}, serve.ErrUnavailable
	}
	targets := smokeMappingTargets{edges: map[string]*storedSmokeEdge{}, versions: versions}
	if schemaVersion < 2 {
		var edge storedSmokeEdge
		edge.kind = "cross_version"
		err = db.QueryRow(ctx, smokeEdgeV1SQL).Scan(
			&edge.fromCode, &edge.fromVersion, &edge.fromCitation, &edge.fromResolved,
			&edge.toCode, &edge.toVersion, &edge.toCitation, &edge.toResolved, &edge.toInRelease,
			&edge.relation, &edge.source, &edge.resolved,
		)
		if err == nil {
			targets.edges["cross_version"] = &edge
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return smokeMappingTargets{}, err
		}
		return targets, nil
	}
	for _, kind := range []string{"within_version", "cross_version", "control_law"} {
		var edge storedSmokeEdge
		edge.kind = kind
		err = db.QueryRow(ctx, smokeEdgeV2SQL, kind).Scan(
			&edge.fromCode, &edge.fromVersion, &edge.fromCitation, &edge.fromResolved,
			&edge.toCode, &edge.toVersion, &edge.toCitation, &edge.toResolved, &edge.toInRelease,
			&edge.lawCountry, &edge.lawDocumentKey, &edge.lawAnchor, &edge.lawRelease,
			&edge.relation, &edge.source, &edge.resolved,
		)
		if err == nil {
			targets.edges[kind] = &edge
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return smokeMappingTargets{}, err
		}
	}
	return targets, nil
}

func checkFrameworksMappings(
	ctx context.Context,
	db *pgxpool.Pool,
	engine mappingQuerier,
	schemaVersion int,
	caller serve.Caller,
	defaultHandle string,
	pageSize int,
	beforeStage func(stage, kind string),
) (int, int, int, error) {
	if beforeStage != nil {
		beforeStage("targets", "")
	}
	targets, err := loadSmokeMappingTargets(ctx, db, schemaVersion)
	if err != nil {
		return 0, 0, 0, frameworksCheckFailure("mapping targets", err)
	}
	var handleChecks, pairChecks, present int
	for _, kind := range []string{"within_version", "cross_version", "control_law"} {
		if edge := targets.edges[kind]; edge != nil {
			present++
			if beforeStage != nil {
				beforeStage("handle", kind)
			}
			handleReq := serve.MappingsRequest{Release: engine.Release(), Handle: edge.fromHandle()}
			if err = requireEdgePresent(ctx, engine, handleReq, caller, *edge, pageSize, "mappings handle", "mappings handle result"); err != nil {
				return 0, 0, 0, err
			}
			handleChecks++
			if kind != "control_law" && edge.toInRelease {
				if beforeStage != nil {
					beforeStage("pair", kind)
				}
				pairReq := serve.MappingsRequest{Release: engine.Release(), From: edge.fromVersionHandle(), To: edge.toVersionHandle()}
				if err = requireEdgePresent(ctx, engine, pairReq, caller, *edge, pageSize, "mappings pair", "mappings pair result"); err != nil {
					return 0, 0, 0, err
				}
				pairChecks++
			}
			continue
		}
		if beforeStage != nil {
			beforeStage("handle", kind)
		}
		handleReq := serve.MappingsRequest{Release: engine.Release(), Handle: defaultHandle}
		if err = requireKindAbsent(ctx, engine, handleReq, caller, kind, pageSize, "mappings handle", "mappings absent handle"); err != nil {
			return 0, 0, 0, err
		}
		handleChecks++
		var from, to string
		switch kind {
		case "within_version":
			from, to = targets.versions[0], targets.versions[0]
		case "cross_version":
			if len(targets.versions) >= 2 {
				from, to = targets.versions[0], targets.versions[1]
			}
		}
		if from != "" && to != "" {
			if beforeStage != nil {
				beforeStage("pair", kind)
			}
			pairReq := serve.MappingsRequest{Release: engine.Release(), From: from, To: to}
			if err = requireKindAbsent(ctx, engine, pairReq, caller, kind, pageSize, "mappings pair", "mappings absent pair"); err != nil {
				return 0, 0, 0, err
			}
			pairChecks++
		}
	}
	return handleChecks, pairChecks, present, nil
}

func requireEdgePresent(
	ctx context.Context,
	engine mappingQuerier,
	req serve.MappingsRequest,
	caller serve.Caller,
	want storedSmokeEdge,
	pageSize int,
	queryStep, resultStep string,
) error {
	req.Limit = pageSize
	seen := map[string]bool{}
	for {
		resp, err := engine.Mappings(ctx, req, caller)
		if err != nil {
			return frameworksCheckFailure(queryStep, err)
		}
		for _, edge := range resp.Edges {
			if mappingEdgeMatches(edge, want) {
				return nil
			}
		}
		if resp.NextCursor == "" {
			return frameworksCheckFailure(resultStep, serve.ErrUnavailable)
		}
		if seen[resp.NextCursor] {
			return frameworksCheckFailure(queryStep, serve.ErrUnavailable)
		}
		seen[resp.NextCursor] = true
		req.Cursor = resp.NextCursor
	}
}

func requireKindAbsent(
	ctx context.Context,
	engine mappingQuerier,
	req serve.MappingsRequest,
	caller serve.Caller,
	kind string,
	pageSize int,
	queryStep, unexpectedStep string,
) error {
	req.Limit = pageSize
	seen := map[string]bool{}
	for {
		resp, err := engine.Mappings(ctx, req, caller)
		if err != nil {
			return frameworksCheckFailure(queryStep, err)
		}
		for _, edge := range resp.Edges {
			if edge.Kind == kind {
				return frameworksCheckFailure(unexpectedStep, serve.ErrUnavailable)
			}
		}
		if resp.NextCursor == "" {
			return nil
		}
		if seen[resp.NextCursor] {
			return frameworksCheckFailure(queryStep, serve.ErrUnavailable)
		}
		seen[resp.NextCursor] = true
		req.Cursor = resp.NextCursor
	}
}

func mappingEdgeMatches(got serve.MappingEdge, want storedSmokeEdge) bool {
	if got.Kind != want.kind || got.Relation != want.relation || got.Source != want.source || got.Resolved != want.resolved {
		return false
	}
	if !mappingControlEndMatches(got.From, want.fromCode, want.fromVersion, want.fromCitation, want.fromResolved) {
		return false
	}
	if want.kind == "control_law" {
		return got.To.Handle == "" && got.To.Code == "" && got.To.Version == "" && got.To.Citation == "" && got.To.Title == "" &&
			want.lawRelease != "" && got.To.Country == want.lawCountry && got.To.Key == want.lawDocumentKey &&
			got.To.Anchor == want.lawAnchor && got.To.Release == want.lawRelease
	}
	return mappingControlEndMatches(got.To, want.toCode, want.toVersion, want.toCitation, want.toResolved)
}

func mappingControlEndMatches(got serve.MappingEnd, code, version, citation string, resolved bool) bool {
	if got.Country != "" || got.Key != "" || got.Anchor != "" || got.Release != "" {
		return false
	}
	if resolved {
		verHandle := "fw:" + code + ":" + version
		return got.Handle == verHandle+"#"+businesskey.EncodeCitation(citation) && got.Version == verHandle && got.Code == "" && got.Citation == citation
	}
	return got.Handle == "" && got.Code == code && got.Version == version && got.Citation == citation && got.Title == ""
}

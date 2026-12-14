package serve

import (
	"context"
	"slices"
)

func (e *Engine) validateMappings(r MappingsRequest) (MappingsRequest, error) {
	if !e.releaseMatches(r.Release) {
		return r, ErrReleaseExpired
	}
	if r.Limit < 0 || r.Limit > 200 || (r.Handle != "" && (r.From != "" || r.To != "")) {
		return r, ErrInvalidRequest
	}
	if r.Limit == 0 {
		r.Limit = 50
	}
	values := []string{r.Handle}
	if r.Handle == "" {
		values = []string{r.From, r.To}
	}
	for _, raw := range values {
		h, err := e.parseEditionHandle(raw)
		if err != nil {
			return r, err
		}
		if (r.Handle != "") != (h.citation != "") {
			return r, ErrInvalidRequest
		}
		if _, found := e.versionFor(h); !found {
			return r, ErrInvalidRequest
		}
	}
	r.Relations = slices.Clone(r.Relations)
	for _, relation := range r.Relations {
		if !slices.Contains([]string{"equivalent", "subset", "superset", "intersects", "related", "moved-to", "incorporated-into"}, relation) {
			return r, ErrInvalidRequest
		}
	}
	slices.Sort(r.Relations)
	r.Relations = slices.Compact(r.Relations)
	if len(r.Relations) == 0 {
		r.Relations = nil
	}
	return r, nil
}

func validMappingCursorKey(r MappingsRequest, key []string) bool {
	if len(key) != 9 {
		return false
	}
	for _, field := range key {
		if field == "" {
			return false
		}
	}
	if key[3] != "control" && key[3] != "law_provision" {
		return false
	}
	if r.Handle == "" {
		from, errFrom := parseHandle(r.From)
		to, errTo := parseHandle(r.To)
		return errFrom == nil && errTo == nil && key[3] == "control" &&
			key[0] == from.code && key[1] == from.version && key[4] == to.code && key[5] == to.version
	}
	h, err := parseHandle(r.Handle)
	if err != nil {
		return false
	}
	outgoing := key[0] == h.code && key[1] == h.version && key[2] == h.citation
	incoming := key[3] == "control" && key[4] == h.code && key[5] == h.version && key[6] == h.citation
	return outgoing || incoming
}

func mappingDigest(r MappingsRequest) string {
	return digestValue(struct {
		Handle, From, To string
		Relations        []string
		Limit            int
	}{r.Handle, r.From, r.To, r.Relations, r.Limit})
}

func (e *Engine) Mappings(ctx context.Context, request MappingsRequest, caller Caller) (MappingsResponse, error) {
	p := e.project(caller)
	response := MappingsResponse{Metadata: e.metadata(p, caller)}
	r, err := e.validateMappings(request)
	if err != nil {
		return response, err
	}
	c := continuation{Operation: "mappings", Release: e.release, Access: p.version, Digest: mappingDigest(r)}
	if r.Cursor != "" {
		c, err = e.decodeContinuation(r.Cursor, "mappings", c.Digest, p)
		if err != nil {
			return response, err
		}
		if !validMappingCursorKey(r, c.Key) || c.Handle != "" || c.Mode != "" || c.Unit != 0 || c.Part != 0 {
			return response, ErrInvalidRequest
		}
	}
	ctx, tx, cancel, err := e.beginOperation(ctx)
	if err != nil {
		return response, err
	}
	defer cancel()
	defer func() { _ = tx.Rollback(context.Background()) }()
	rows, err := e.loadMappingRows(ctx, tx, r, c.Key, r.Limit+1)
	if err != nil {
		return response, err
	}
	hasMore := len(rows) > r.Limit
	if hasMore {
		rows = rows[:r.Limit]
	}
	if err = e.mappingEvidence(ctx, tx, rows, p); err != nil {
		return response, err
	}
	if tx.Commit(ctx) != nil {
		return response, ErrUnavailable
	}
	for _, row := range rows {
		response.Edges = append(response.Edges, boundedEvidence(row.value))
	}
	if hasMore {
		c.Key = rows[len(rows)-1].key
		response.NextCursor = e.encodeContinuation(c)
	}
	return response, nil
}

func boundedEvidence(edge MappingEdge) MappingEdge {
	runes := []rune(edge.Evidence)
	if len(runes) > 2000 {
		edge.Evidence = string(runes[:cutBoundary(runes, 2000)])
		value := true
		edge.EvidenceTruncated = &value
	}
	return edge
}

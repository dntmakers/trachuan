package serve

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"

	"danny.vn/trachuan/internal/embedding"
	"github.com/jackc/pgx/v5"
)

const transactionSettingsSQL = `SELECT set_config('statement_timeout','2000',true),
 set_config('plan_cache_mode','force_custom_plan',true),set_config('enable_seqscan','off',true),
 set_config('enable_indexscan','on',true),set_config('enable_bitmapscan','on',true)`

type searchRoute struct {
	ids      []int64
	controls map[int64]*control
	scan     map[int64]*control
	lookup   []ranked
	pins     []ranked
	whole    bool
}

type searchRun struct {
	response   Response
	request    Request
	projection projection
	route      searchRoute
	vector     []float32
	ranks      rankResult
	position   int
	lookup     bool
	threshold  float64
}

func (e *Engine) Search(ctx context.Context, request Request, caller Caller) (Response, error) {
	run, err := e.search(ctx, request, caller, nil)
	return run.response, err
}

func (e *Engine) search(ctx context.Context, request Request, caller Caller, observation *calibrationObservation) (searchRun, error) {
	p := e.project(caller)
	if observation != nil && observation.entitled {
		p.licensedPath = true
	}
	run := searchRun{response: Response{Release: e.release, AccessSetVersion: p.version, AccessUnavailable: caller.AccessUnavailable}}
	response := &run.response
	r, err := e.validate(request)
	if err != nil {
		return run, err
	}
	position, err := e.cursorPosition(r.Cursor, r, p)
	if err != nil {
		return run, err
	}
	if e.db == nil || e.embedder == nil {
		return run, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	tx, err := e.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return run, ErrUnavailable
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, transactionSettingsSQL); err != nil {
		return run, ErrUnavailable
	}
	p, route := e.route(r, p)
	var chunks []candidate
	var vector []float32
	if !route.whole {
		embedded, embedErr := e.embed(ctx, r.Query)
		if embedErr != nil {
			return run, embedErr
		}
		vector = embedded.Values
		var collectErr error
		chunks, collectErr = e.collect(ctx, tx, p, vector, r.Query, route.scan)
		if collectErr != nil {
			return run, collectErr
		}
	}
	ranks, lookup := e.settle(p, route, chunks)
	if !route.whole && ctx.Err() != nil {
		return run, ErrUnavailable
	}
	rankedHits := ranks.hits
	var threshold float64
	if observation != nil {
		observation.lookup = lookup
		if !lookup && len(rankedHits) > 0 {
			observation.cosine = &rankedHits[0].cosine
		}
	} else if !lookup {
		threshold = e.threshold(p.licensedPath)
		abstainBelow(response, rankedHits, threshold)
	}
	if position > len(rankedHits) {
		return run, ErrInvalidRequest
	}
	page := rankedHits[position:min(len(rankedHits), position+r.Limit)]
	hits, frameworks, err := e.hydrate(ctx, tx, page, route.controls, p)
	if err != nil {
		return run, err
	}
	gaps, err := e.searchGaps(ctx, tx, route.ids, p)
	if err != nil {
		return run, err
	}
	if tx.Commit(ctx) != nil {
		return run, ErrUnavailable
	}
	response.Hits, response.Frameworks, response.Gaps = hits, frameworks, gaps
	if next := position + len(page); next < len(rankedHits) {
		response.NextCursor = e.encodeCursor(r, p, next)
	}
	run.request, run.projection, run.route, run.vector, run.ranks, run.position, run.lookup, run.threshold = r, p, route, vector, ranks, position, lookup, threshold
	return run, nil
}

func (e *Engine) route(r Request, p projection) (projection, searchRoute) {
	ids := e.selectVersions(r)
	if p.licensedPath {
		p = p.restrict(ids)
	}
	controls := e.controlsFor(ids)
	lookup := e.lookup(r.Query, controls)
	if len(lookup) > 0 {
		return p, searchRoute{ids: ids, controls: controls, lookup: lookup, whole: true}
	}
	route := searchRoute{ids: ids, controls: controls, scan: controls}
	if p.licensedPath {
		route.pins = e.terminalPins(r.Query, controls)
	} else {
		route.scan = e.controlsFor(e.selectVersions(Request{}))
	}
	return p, route
}

func (e *Engine) settle(p projection, route searchRoute, chunks []candidate) (rankResult, bool) {
	if route.whole {
		return rankResult{hits: route.lookup}, true
	}
	if p.licensedPath {
		result := e.rankLicensed(chunks, route.controls)
		result.hits = prependPins(route.pins, result.hits)
		return result, len(route.pins) > 0
	}
	return e.rankFiltered(chunks, route.scan, route.controls), false
}

func (e *Engine) lookup(query string, controls map[int64]*control) []ranked {
	versions := map[int64]version{}
	for _, v := range e.versions {
		versions[v.id] = v
	}
	routes := e.citations(query)
	routeSet := make(map[citationRoute]bool, len(routes))
	for _, route := range routes {
		routeSet[route] = true
	}
	for _, route := range routes {
		var result []ranked
		for _, c := range controls {
			v := versions[c.versionID]
			if v.info.Code != route.code || c.norm != route.citation {
				continue
			}
			if routeSet[citationRoute{code: route.code, citation: route.citation, cisBenchmark: v.cisBenchmark}] {
				result = append(result, ranked{controlID: c.id, lookup: true})
			}
		}
		if len(result) > 0 {
			sort.Slice(result, func(i, j int) bool { return e.less(controls[result[i].controlID], controls[result[j].controlID]) })
			return result
		}
	}
	return nil
}

func (e *Engine) embed(ctx context.Context, query string) (embedding.Vector, error) {
	v, err := e.embedder.Embed(ctx, query)
	if err != nil {
		var service *embedding.Error
		if errors.As(err, &service) {
			if service.Status == 429 || service.Code == "busy" {
				return v, ErrRateLimited
			}
			if service.Code == "query_too_long" || service.Code == "input_too_long" {
				return v, ErrInvalidRequest
			}
		}
		return v, ErrUnavailable
	}
	return v, validateVector(v, e.dense.Query)
}

func validateVector(v embedding.Vector, r embedding.Recipe) error {
	if v.TokenCount > r.TokenCap {
		return ErrInvalidRequest
	}
	if len(v.Values) != r.Dimensions || v.RecipeHash != r.Hash() || v.TokenCount <= 0 {
		return ErrUnavailable
	}
	norm := 0.0
	for _, value := range v.Values {
		if !finite(float64(value)) {
			return ErrUnavailable
		}
		norm += float64(value) * float64(value)
	}
	if math.Abs(math.Sqrt(norm)-1) > .001 {
		return ErrUnavailable
	}
	return nil
}

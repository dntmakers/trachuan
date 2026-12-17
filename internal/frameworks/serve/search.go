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

type searchRun struct {
	response   Response
	request    Request
	projection projection
	ids        []int64
	pins       []ranked
	vector     []float32
	ranks      rankResult
	position   int
	lookup     bool
	whole      bool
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
	ids := e.selectVersions(r)
	if p.licensedPath {
		p = p.restrict(ids)
	}
	controls := e.controlsFor(ids)
	rankedHits := e.lookup(r.Query, controls)
	whole := len(rankedHits) > 0
	lookup := whole
	var pins []ranked
	var vector []float32
	var ranks rankResult
	if whole {
		ranks = rankResult{hits: rankedHits}
	} else {
		scanControls := controls
		if p.licensedPath {
			pins = e.terminalPins(r.Query, controls)
		} else {
			scanControls = e.controlsFor(e.selectVersions(Request{}))
		}
		embedded, embedErr := e.embed(ctx, r.Query)
		if embedErr != nil {
			return run, embedErr
		}
		vector = embedded.Values
		chunks, collectErr := e.collect(ctx, tx, p, vector, r.Query, scanControls)
		if collectErr != nil {
			return run, collectErr
		}
		if p.licensedPath {
			ranks = e.rankLicensed(chunks, controls)
			ranks.hits = prependPins(pins, ranks.hits)
			lookup = len(pins) > 0
		} else {
			ranks = e.rankFiltered(chunks, scanControls, controls)
		}
		if ctx.Err() != nil {
			return run, ErrUnavailable
		}
		rankedHits = ranks.hits
	}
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
	hits, frameworks, err := e.hydrate(ctx, tx, page, controls, p)
	if err != nil {
		return run, err
	}
	gaps, err := e.searchGaps(ctx, tx, ids, p)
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
	run.request, run.projection, run.ids, run.pins, run.vector, run.ranks, run.position, run.lookup, run.whole, run.threshold = r, p, ids, pins, vector, ranks, position, lookup, whole, threshold
	return run, nil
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

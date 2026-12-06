package build

import (
	"context"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/classify"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
)

type Recipes struct {
	Dense   embedding.Recipe
	Lexical lexical.Recipe
}

type Counts struct {
	Documents, SourceFiles, Provisions, Chunks, DenseVectors, Rejected, UnavailableArtifacts, Relations, Gaps int64
	LexicalStats                                                                                              lexical.StatsSummary
	Taxonomy                                                                                                  TaxonomyStats
	Summary                                                                                                   SummaryStats
	inheritedRows                                                                                             int64
	validity                                                                                                  validityResult
	knowledge                                                                                                 knowledge.Report
}

type loader struct {
	pins            map[string]source.Pin
	tx              pgx.Tx
	inv             Inventory
	artifacts       artifact.Store
	recipes         Recipes
	codes           map[string]source.StatusCode
	items           map[string]map[string]InventoryItem
	docs            map[string]*loadedDocument
	present         map[string]bool
	members         map[string]membership.Entry
	provenanceFiles map[string][]provenanceFile
	verified        map[string]verifiedFetch
	gaps            []InventoryGap
	counts          Counts
}

type LoadOptions struct {
	HeadingExclusions []source.HeadingExclusion
	Pins              []source.Pin
	CentralIssuers    map[string]string
	Taxonomy          TaxonomyInput
	classification    *classify.ClassificationSet
	Knowledge         KnowledgeInput
	ObserveKnowledge  bool
	Durations         map[string]int64
	verified          map[string]verifiedFetch
}

func Load(ctx context.Context, conn *pgx.Conn, inv Inventory, artifacts artifact.Store, recipes Recipes, codes map[string]source.StatusCode, corrections []source.Correction, asOf string, options ...LoadOptions) (Counts, error) {
	opts := LoadOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	if !opts.Knowledge.Empty() {
		selected, selectErr := opts.Knowledge.forMode(inv.Country, opts.ObserveKnowledge)
		if selectErr != nil {
			return Counts{}, selectErr
		}
		opts.Knowledge = selected
	}
	timings := phases{}
	if opts.Durations != nil {
		timings = opts.Durations
	}
	if conn == nil {
		return Counts{}, fmt.Errorf("corpus connection is nil")
	}
	if recipes.Lexical != lexical.Recipe1() {
		return Counts{}, fmt.Errorf("unsupported lexical recipe")
	}
	if opts.verified == nil {
		opts.verified = make(map[string]verifiedFetch)
		for _, item := range inv.Items {
			if item.Stage != "fetch" || item.State != "done" {
				continue
			}
			result := readIdentityFetch(artifacts, item)
			if result.err != nil {
				return Counts{}, result.err
			}
			opts.verified[item.ItemKey] = verifiedFetch{document: result.detail, dir: result.dir, hash: *item.ArtifactSHA256}
		}
	}
	for code, v := range codes {
		current := v.Class == "in_force" || v.Class == "partial"
		valid := current || v.Class == "expired" || v.Class == "not_yet" || v.Class == "suspended" || v.Class == "unknown"
		if !valid || current != v.Current {
			return Counts{}, fmt.Errorf("invalid status mapping %q", code)
		}
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return Counts{}, fmt.Errorf("begin corpus load: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	l := loader{tx: tx, inv: inv.sorted(), artifacts: artifacts, recipes: recipes, codes: codes, items: make(map[string]map[string]InventoryItem), docs: make(map[string]*loadedDocument), present: inv.Presence(), members: map[string]membership.Entry{}, provenanceFiles: map[string][]provenanceFile{}, gaps: append([]InventoryGap{}, inv.Gaps...), verified: opts.verified}
	l.pins = map[string]source.Pin{}
	for _, pin := range opts.Pins {
		l.pins[pin.Key] = pin
	}
	for _, item := range l.inv.Items {
		if l.items[item.Stage] == nil {
			l.items[item.Stage] = make(map[string]InventoryItem)
		}
		l.items[item.Stage][item.ItemKey] = item
	}
	for _, file := range inv.Provenance.Files {
		l.provenanceFiles[file.DocumentKey] = append(l.provenanceFiles[file.DocumentKey], file)
	}
	l.addMembershipGaps()
	if err = l.reconcileInventory(); err != nil {
		return Counts{}, err
	}
	phaseStart := time.Now()
	if err = l.loadDocuments(ctx); err != nil {
		return Counts{}, err
	}
	timings.observe("load_documents", phaseStart)
	if _, err = tx.Exec(ctx, `CREATE TEMP TABLE build_chunk ON COMMIT DROP AS SELECT id,document_id,provision_id,ordinal,context_prefix,content,spans,input_sha256,token_count,embedding FROM chunk WITH NO DATA; CREATE UNIQUE INDEX ON build_chunk(id)`); err != nil {
		return Counts{}, fmt.Errorf("create chunk staging table: %w", err)
	}
	phaseStart = time.Now()
	if err = l.loadChunks(ctx); err != nil {
		return Counts{}, err
	}
	timings.observe("load_chunks", phaseStart)
	phaseStart = time.Now()
	l.counts.LexicalStats, err = loadLexical(ctx, tx, recipes.Lexical)
	if err != nil {
		return Counts{}, err
	}
	timings.observe("load_lexical", phaseStart)
	phaseStart = time.Now()
	if err = l.loadRelations(ctx, opts.CentralIssuers); err != nil {
		return Counts{}, err
	}
	timings.observe("load_relations", phaseStart)
	if err = l.deriveConsolidated(ctx); err != nil {
		return Counts{}, err
	}
	if !opts.Knowledge.Empty() {
		phaseStart = time.Now()
		if err = l.loadKnowledge(ctx, opts.Knowledge, opts.ObserveKnowledge); err != nil {
			return Counts{}, err
		}
		timings.observe("load_knowledge", phaseStart)
	}
	phaseStart = time.Now()
	l.counts.validity, err = l.loadValidity(ctx, corrections, asOf)
	if err != nil {
		return Counts{}, err
	}
	timings.observe("load_validity", phaseStart)
	phaseStart = time.Now()
	if err = l.loadTaxonomy(ctx, opts.Taxonomy, opts.classification); err != nil {
		return Counts{}, err
	}
	timings.observe("load_taxonomy", phaseStart)
	if err = l.loadSummaries(ctx, opts.HeadingExclusions); err != nil {
		return Counts{}, err
	}
	if err = l.loadGaps(ctx); err != nil {
		return Counts{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Counts{}, fmt.Errorf("commit corpus load: %w", err)
	}
	return l.counts, nil
}

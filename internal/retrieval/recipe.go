package retrieval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

type ANNRecipe struct {
	PoolMin           int    `json:"pool_min"`
	PoolMultiplier    int    `json:"pool_multiplier"`
	EFMax             int    `json:"ef_max"`
	IterativeScan     string `json:"iterative_scan"`
	PlanCacheMode     string `json:"plan_cache_mode"`
	MaxScanTuples     int    `json:"max_scan_tuples"`
	ScanMemMultiplier int    `json:"scan_mem_multiplier"`
	Fallback          string `json:"fallback"`
}

type RRFRecipe struct {
	K                   int     `json:"k"`
	DenseWeight         float64 `json:"dense_weight"`
	LexicalWeight       float64 `json:"lexical_weight"`
	RoutedLexicalWeight float64 `json:"routed_lexical_weight"`
}

const (
	StatusProvisionalOldProduct = "provisional-old-product"
	StatusOldProductDevelopment = "old-product+development"
)

type AbstentionRecipe struct {
	Statistic         string   `json:"statistic"`
	Threshold         *float64 `json:"threshold,omitempty"`
	Status            string   `json:"status"`
	CalibrationSHA256 string   `json:"calibration_sha256,omitempty"`
}

type Recipe struct {
	Version                 int              `json:"version"`
	DenseDepth              int              `json:"dense_depth"`
	LexicalDepth            int              `json:"lexical_depth"`
	ANN                     ANNRecipe        `json:"ann"`
	RRF                     RRFRecipe        `json:"rrf"`
	Ties                    string           `json:"ties"`
	Routing                 string           `json:"routing"`
	Group                   string           `json:"group"`
	Reducer                 string           `json:"reducer"`
	HydrateMultiplier       int              `json:"hydrate_multiplier"`
	DocumentCap             int              `json:"document_cap"`
	NonCurrentTail          int              `json:"non_current_tail"`
	Backfill                string           `json:"backfill"`
	FamilyCollapse          string           `json:"family_collapse"`
	SiblingMerge            string           `json:"sibling_merge,omitempty"`
	ContextScope            string           `json:"context_scope"`
	Validity                string           `json:"validity"`
	DefaultInForceOnly      bool             `json:"default_in_force_only"`
	QueryGate               string           `json:"query_gate"`
	Evidence                string           `json:"evidence"`
	EvidenceRuneCap         int              `json:"evidence_rune_cap"`
	RelationCap             int              `json:"relation_cap"`
	RelationEvidenceRuneCap int              `json:"relation_evidence_rune_cap"`
	Abstention              AbstentionRecipe `json:"abstention"`
}

func Recipe2() Recipe {
	return Recipe{2, 50, 50, ANNRecipe{400, 24, 1000, "strict_order", "force_custom_plan", 20000, 1, "exact"}, RRFRecipe{60, 1, .5, 1}, "score-id", "vn-number/1", "nearest-khoan", "max", 8, 5, 2, "demoted-order", "off-unverified-alignment", "", "number-routed/1", "document-dates/3", true, "vn-marks/1", "source-spans/1", 14000, 20, 1000, AbstentionRecipe{"first-group-best-member-cosine", nil, StatusProvisionalOldProduct, ""}}
}

func Recipe3() Recipe {
	r := Recipe2()
	r.Version = 3
	r.SiblingMerge = "article-clauses/1"
	return r
}

func Recipe4() Recipe {
	r := Recipe3()
	r.Version = 4
	r.QueryGate = "vn-restore/1"
	return r
}

func Recipe5() Recipe {
	r := Recipe4()
	r.Version = 5
	r.Routing = "vn-number/2"
	return r
}

func SupportedRecipes() []Recipe {
	bases := []Recipe{Recipe2(), Recipe3(), Recipe4(), Recipe5()}
	recipes := make([]Recipe, 0, 2*len(bases))
	for _, base := range bases {
		for _, status := range []string{StatusOldProductDevelopment, StatusProvisionalOldProduct} {
			base.Abstention.Status = status
			recipes = append(recipes, base)
		}
	}
	return recipes
}

func (r Recipe) Supported() bool {
	r.Abstention.Threshold = nil
	r.Abstention.CalibrationSHA256 = ""
	return slices.Contains(SupportedRecipes(), r)
}

func (r Recipe) restoresUnmarkedQueries() bool { return r.QueryGate == "vn-restore/1" }

func (r Recipe) numberNormalizer() func(string) string {
	if r.Routing == "vn-number/2" {
		return NormalizeNumberV3
	}
	return NormalizeNumberV2
}

func (r Recipe) JSON() ([]byte, error) { return json.Marshal(r) }

func (r Recipe) Hash() string {
	b, e := r.JSON()
	if e != nil {
		return ""
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

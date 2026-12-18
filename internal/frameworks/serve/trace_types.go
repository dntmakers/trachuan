//go:build frameworksproof

package serve

const traceScanReleaseWide = "release_wide"

type TraceRecipe struct {
	Version       int
	DenseDepth    int
	LexicalDepth  int
	K             int
	DenseWeight   float64
	LexicalWeight float64
}

type TraceRequest struct {
	Filters                map[string][]string
	ReleaseBodyVersions    []string
	ReleaseReducedVersions []string
	ScanBodyVersions       []string
	ScanReducedVersions    []string
	Path                   string
	Route                  string
	WholeLookup            bool
	Pins                   []string
	QuerySHA256            string
	QueryVectorRef         *string
	Statistics             *string
	Scan                   *string
}

type TracedTieKey struct {
	VersionOrder int
	Order        []int
	Citation     string
}

type TracedControl struct {
	Handle              string
	Free                bool
	TieKey              TracedTieKey
	DenseChunk          *int
	Cosine              *float64
	LexicalChunk        *int
	BM25                *float64
	DenseRank           *int
	LexicalRank         *int
	EffectiveRank       *int
	DenseDepth          *int
	LexicalDepth        int
	DenseKept           *bool
	LexicalKept         *bool
	DenseContribution   float64
	LexicalContribution float64
	Base                *float64
	Floor               *float64
	Credit              *float64
	Score               *float64
	Chunk               *int
}

type TracedFamily struct {
	Handle     string
	Family     string
	Position   int
	Deferred   *bool
	Capped     *bool
	Removed    bool
	FillSource *string
}

type TracedRank struct {
	Handle       string
	Lookup       bool
	Score        *float64
	Cosine       *float64
	ChunkOrdinal *int
	FillSource   string
}

type SearchTrace struct {
	Response    Response
	Err         error
	Recipe      TraceRecipe
	Request     TraceRequest
	Lookup      bool
	Decision    string
	Global      []TracedControl
	Restricted  []TracedControl
	Families    []TracedFamily
	Cap         *int
	Removed     []string
	Order       []TracedRank
	Position    int
	FirstCosine *float64
	Threshold   *float64
}

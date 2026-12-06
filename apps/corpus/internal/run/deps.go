package run

import (
	"context"
	"encoding/json"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/client"
)

type ReleaseVerifier func(ctx context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error)

type Deps struct {
	Artifacts                                artifact.Store
	TaskQueue                                string
	BatchesInFlight                          int
	FetchBatchesInFlight                     int
	HeartbeatTimeout                         time.Duration
	DB                                       *pgxpool.Pool
	Temporal                                 client.Client
	RecipesFor                               func(stage.Snapshot) map[string]string
	Stages                                   []string
	SourceList                               json.RawMessage
	PreviousReport                           ReportChoice
	ClassificationSetSHA256, TaxonomyVersion string
	NoClassificationSet                      bool
	GapPolicy                                *stage.GapPolicy
	VerifyRelease                            ReleaseVerifier
	CheckDiskSpace                           func(path string, needed uint64) error
	Notice                                   func(string)
	Now                                      func() time.Time
}

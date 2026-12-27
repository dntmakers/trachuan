//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
)

type RestoredDatabase struct {
	Conn       *pgx.Conn
	OpenEngine func(context.Context) (*serve.Engine, func(), error)
}

type RunDatabase interface {
	build.Database
	build.Evaluator
	OpenCalibration(context.Context, *pgx.Conn) (build.CalibrationEngine, func(), error)
	Restore(context.Context, string, Member, func(context.Context, RestoredDatabase) error) error
}

type ReleaseRole string

const (
	RoleSigned   ReleaseRole = "signed"
	RoleRecorded ReleaseRole = "recorded"
	RoleBaseline ReleaseRole = "baseline"
	RoleTrial    ReleaseRole = "trial"
)

type BuiltRelease struct {
	Role ReleaseRole
	Pool string
	Run  build.ProofBuiltRun
}

type BuiltPair struct {
	Pool     string
	Baseline BuiltRelease
	Trial    BuiltRelease
}

type ReleaseBinding struct {
	Rel             string
	Recipe          int
	RecipeHashes    map[string]string
	RetrievalRecipe json.RawMessage
	Identity        Member
}

type ReplayRelease struct {
	Role           ReleaseRole
	Pool           string
	Dump           Member
	Binding        ReleaseBinding
	Versions       []VersionKey
	LexicalRuntime map[string]string
	Cases          []build.GoldenCase
	Controls       []build.Control
	Report         build.EvaluationReport
}

type ReleaseReplay struct {
	Release ReplayRelease
	Scored  []build.CaseResult
	Vectors *VectorLog
	Pool    PoolRow
	Former  FormerPoolIdentity
}

type GateResult struct {
	Gate   string `json:"gate"`
	Key    string `json:"key"`
	Pass   bool   `json:"pass"`
	Reason string `json:"reason"`
}

type ParityClaim struct {
	Pool  string
	Equal bool
}

type RunClaims struct {
	Parity  []ParityClaim
	Vectors []VectorRow
}

type RecordedRun struct {
	Pairs       []BuiltPair
	Releases    []ReplayRelease
	Pools       []PoolRow
	Outcomes    []OutcomeRow
	Comparisons []ComparisonRow
	Retention   []RetentionRow
	Gates       []GateResult
	Unverified  RunClaims
}

type RunEvidence struct {
	Pairs       []BuiltPair
	Releases    []ReplayRelease
	Vectors     []VectorRow
	Pools       []PoolRow
	Outcomes    []OutcomeRow
	Comparisons []ComparisonRow
	Retention   []RetentionRow
	Gates       []GateResult
}

package evaluation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"reflect"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/abstention"
)

type Engine interface {
	Prepare(context.Context, retrieval.Request) (retrieval.Prepared, error)
	PrepareLegacy(context.Context, retrieval.Request) (retrieval.Prepared, error)
	Collect(context.Context, retrieval.Prepared, retrieval.Depths) (retrieval.Arms, error)
	Present(context.Context, retrieval.Response, retrieval.Detail) (retrieval.SearchResult, error)
	Release() retrieval.Release
}

type CalibrationCandidate = abstention.Candidate

type Calibration struct {
	Status                 string                   `json:"status"`
	Threshold              float64                  `json:"threshold"`
	Success                bool                     `json:"success"`
	PositiveAnswerRate     *float64                 `json:"positive_answer_rate"`
	NegativeAbstentionRate *float64                 `json:"negative_abstention_rate"`
	BalancedAccuracy       *float64                 `json:"balanced_accuracy"`
	Scores                 []CalibrationObservation `json:"scores"`
	Candidates             []CalibrationCandidate   `json:"candidates"`
	FixtureHashes          FixtureHashes            `json:"fixture_hashes"`
	RecipeHash             string                   `json:"recipe_hash"`
	EvaluationDate         retrieval.Date           `json:"evaluation_date"`
}

type CalibrationObservation struct {
	CaseID   string   `json:"case_id"`
	Negative bool     `json:"negative"`
	Cosine   *float64 `json:"cosine"`
}
type calibrationScore struct {
	value    float64
	negative bool
	empty    bool
}

func calibrationThreshold(scores []calibrationScore) (float64, []CalibrationCandidate) {
	shared := make([]abstention.Score, 0, len(scores))
	for _, score := range scores {
		shared = append(shared, abstention.Score{Value: score.value, Negative: score.negative, Empty: score.empty})
	}
	return abstention.Threshold(shared)
}

func (suite Suite) CalibrationStatus() string {
	if len(suite.Development) > 0 {
		return retrieval.StatusOldProductDevelopment
	}
	return retrieval.StatusProvisionalOldProduct
}

func (suite Suite) ValidateCalibration(result Calibration, artifact []byte, draft, final retrieval.Recipe) error {
	var decoded Calibration
	if err := json.Unmarshal(artifact, &decoded); err != nil {
		return fmt.Errorf("decode calibration: %w", err)
	}
	var fields map[string]json.RawMessage
	if _, err := exactjson.CanonicalJSON(artifact); err != nil || json.Unmarshal(artifact, &fields) != nil || !exactjson.MatchesJSON(fields["threshold"], result.Threshold) {
		return fmt.Errorf("calibration threshold does not match result")
	}
	if !reflect.DeepEqual(decoded, result) {
		return fmt.Errorf("calibration artifact does not match result")
	}
	status := suite.CalibrationStatus()
	if result.Status != status || draft.Abstention.Status != status || final.Abstention.Status != status {
		return fmt.Errorf("calibration status does not match suite")
	}
	if final.Abstention.Threshold == nil || *final.Abstention.Threshold != result.Threshold || final.Abstention.CalibrationSHA256 != fmt.Sprintf("%x", sha256.Sum256(artifact)) {
		return fmt.Errorf("final calibration threshold or artifact hash does not match")
	}
	draft.Abstention.Threshold = nil
	draft.Abstention.CalibrationSHA256 = ""
	final.Abstention.Threshold = nil
	final.Abstention.CalibrationSHA256 = ""
	draftHash := draft.Hash()
	if draftHash == "" || result.RecipeHash != draftHash || final.Hash() != draftHash {
		return fmt.Errorf("calibration policy does not match draft and final recipes")
	}
	return nil
}

func (suite Suite) CalibrateConsistent(ctx context.Context, engine Engine) (Calibration, error) {
	draft := engine.Release().RetrievalRecipe
	result, err := Calibrate(ctx, engine, suite)
	if err != nil {
		return Calibration{}, err
	}
	artifact, err := json.Marshal(result)
	if err != nil {
		return Calibration{}, fmt.Errorf("encode calibration: %w", err)
	}
	final := draft
	final.Abstention.Threshold = &result.Threshold
	final.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(artifact))
	if err = suite.ValidateCalibration(result, artifact, draft, final); err != nil {
		return Calibration{}, err
	}
	return result, nil
}

func Calibrate(ctx context.Context, engine Engine, suite Suite) (Calibration, error) {
	return calibrate(ctx, engine, suite, caseConcurrency)
}

func calibrate(ctx context.Context, engine Engine, suite Suite, limit int) (Calibration, error) {
	if err := validateSuite(suite); err != nil {
		return Calibration{}, err
	}
	recipe := engine.Release().RetrievalRecipe
	recipe.Abstention.Threshold = nil
	recipe.Abstention.CalibrationSHA256 = ""
	out := Calibration{Status: retrieval.StatusProvisionalOldProduct, FixtureHashes: suite.Hashes, RecipeHash: recipe.Hash()}
	if len(suite.Development) > 0 {
		out.Status = retrieval.StatusOldProductDevelopment
	}
	rejects := rejectionSet(suite)
	scores := []calibrationScore{}
	var cases []Case
	for _, c := range append(append([]Case{}, suite.Legacy...), suite.Development...) {
		if !rejects[c.ID] {
			cases = append(cases, c)
		}
	}
	depths := retrieval.Depths{Dense: recipe.DenseDepth, Lexical: recipe.LexicalDepth}
	pool := newOrderedPool(ctx, len(cases), limit, func(ctx context.Context, i int) calibrationPrefetch {
		return prefetchCalibration(ctx, engine, cases[i], depths)
	})
	results := make([]calibrationPrefetch, len(cases))
	for i := range cases {
		results[i] = pool.take(i)
	}
	pool.stop()
	for i := range cases {
		if sqlState(results[i].collectErr) == "57014" {
			results[i].arms, results[i].collectErr = engine.Collect(ctx, results[i].prepared, depths)
		}
	}
	for i, c := range cases {
		result := results[i]
		p, err := result.prepared, result.prepareErr
		if err != nil {
			return Calibration{}, fmt.Errorf("prepare case %s: %w", c.ID, OfflineError(err))
		}
		observation := CalibrationObservation{CaseID: c.ID, Negative: c.ExpectAbstain}
		score := calibrationScore{negative: c.ExpectAbstain, empty: true}
		if p.Validation.Accepted {
			arms, err := result.arms, result.collectErr
			if err != nil {
				return Calibration{}, fmt.Errorf("collect case %s: %w", c.ID, OfflineError(err))
			}
			out.EvaluationDate = arms.Date
			ranking, err := retrieval.Rank(arms, recipe, 8, "hybrid")
			if err != nil {
				return Calibration{}, fmt.Errorf("rank case %s: %w", c.ID, OfflineError(err))
			}
			if ranking.FirstBestCosine != nil {
				v := *ranking.FirstBestCosine
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return Calibration{}, fmt.Errorf("invalid cosine for case %s", c.ID)
				}
				v = max(-1, min(1, v))
				observation.Cosine = &v
				score.value = v
				score.empty = false
			}
		}
		scores = append(scores, score)
		out.Scores = append(out.Scores, observation)
	}
	out.Threshold, out.Candidates = calibrationThreshold(scores)
	for _, c := range out.Candidates {
		if c.Threshold != out.Threshold {
			continue
		}
		out.PositiveAnswerRate = ratio(c.TN, c.TN+c.FP)
		out.NegativeAbstentionRate = ratio(c.TP, c.TP+c.FN)
		out.Success = out.PositiveAnswerRate != nil && out.NegativeAbstentionRate != nil
		if out.Success {
			v := (*out.PositiveAnswerRate + *out.NegativeAbstentionRate) / 2
			out.BalancedAccuracy = &v
		}
		break
	}
	return out, nil
}

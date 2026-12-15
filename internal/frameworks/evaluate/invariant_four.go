package evaluate

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
)

type entitledEngine interface {
	EntitledCalibrationSearch(context.Context, string) (*float64, bool, error)
	EntitledCalibrationRecipeHash() string
}
type entitledPath struct{ entitledEngine }

func (e entitledPath) CalibrationRecipeHash() string { return e.EntitledCalibrationRecipeHash() }
func (e entitledPath) CalibrationSearch(ctx context.Context, q string) (*float64, bool, error) {
	return e.EntitledCalibrationSearch(ctx, q)
}

func fourRequest(req EvaluationRequest) bool {
	version := req.RetrievalRecipe["version"]
	return req.EntitledCalibration != nil || version == json.Number("4") || version == 4 || version == float64(4)
}

func checkCalibration(ctx context.Context, engine Engine, req EvaluationRequest) error {
	public, err := build.CalibrateCases(ctx, engine, req.Cases, req.CaseFileSHA256)
	if err != nil {
		return err
	}
	mismatch := errors.New("calibration record mismatch")
	if req.Calibration == nil || public.Threshold != req.Calibration.Threshold {
		return mismatch
	}
	if !fourRequest(req) {
		return nil
	}
	e, ok := engine.(entitledEngine)
	if !ok || req.EntitledCalibration == nil || !reflect.DeepEqual(public, *req.Calibration) {
		return mismatch
	}
	entitled, err := build.CalibrateCases(ctx, entitledPath{e}, req.Cases, req.CaseFileSHA256)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(entitled, *req.EntitledCalibration) {
		return mismatch
	}
	return nil
}

func retentionFailures(ctx context.Context, engine Engine, cases []GoldenCase, scored []CaseResult, caller serve.Caller) []InvariantFailure {
	var failures []InvariantFailure
	for i, c := range cases {
		if c.Adjudication != "accepted" || c.Negative || c.Access != "free" {
			continue
		}
		for _, mode := range []string{"open", "filtered"} {
			free := scored[i].CaseSets["public"][mode]
			if free.Rank == 0 && !free.Error {
				continue
			}
			full := scored[i].CaseSets["licensed"][mode]
			hit := !free.Error && !full.Error && full.Rank > 0 && full.Rank <= 8
			if caller.Readable != nil {
				response, err := engine.Search(ctx, caseRequest(c, mode), caller)
				if err != nil || caseOutcome(c, response, err, nil).Rank == 0 {
					hit = false
				}
			}
			if !hit {
				failures = append(failures, InvariantFailure{Operation: "free_hit_retention", Class: "body_index", CaseID: c.ID, Mode: mode})
			}
		}
	}
	return failures
}

func checkRetention(ctx context.Context, engine Engine, req EvaluationRequest, rows []CaseResult, result *InvariantResult) {
	for i := range result.Callers {
		r := &result.Callers[i]
		caller := serve.Caller{}
		if r.Caller != "free-only" {
			caller.Readable = func(code, access string) bool { return access == "free" || code == r.Caller }
		}
		failures := retentionFailures(ctx, engine, req.Cases, rows, caller)
		if len(failures) > 0 {
			r.Failures = append(r.Failures, failures...)
			r.Pass = false
			result.Pass = false
			class := r.Classes["body_index"]
			class.Pass = false
			r.Classes["body_index"] = class
		}
	}
}

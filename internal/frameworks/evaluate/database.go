package evaluate

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
)

func Restored(ctx context.Context, req EvaluationRequest, restore Restore, open Opener) (EvaluationResult, error) {
	var result EvaluationResult
	if restore == nil || open == nil {
		return result, fmt.Errorf("evaluation dependencies unavailable")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return result, hide("create evaluation cursor key", err)
	}
	err := restore(ctx, req.DatabaseRequest, "_eval", false, func(ctx context.Context, conn *pgx.Conn) error {
		version, err := verifyRestoredVersion(ctx, conn, req)
		if err != nil {
			return err
		}
		if req.InspectRestored != nil {
			if inspectErr := req.InspectRestored(ctx, conn); inspectErr != nil {
				return inspectErr
			}
		}
		result.Restored = true
		gaps, err := build.ReadEvaluationGaps(ctx, conn)
		if err != nil {
			return err
		}
		result.Gaps = gaps
		engine, closeEngine, err := open(ctx, conn, key)
		if err != nil {
			return hide("open evaluation engine", err)
		}
		defer closeEngine()
		status, err := engine.CorpusStatus(ctx, serve.StatusRequest{}, fullCaller())
		if err != nil {
			return hide("read evaluation status", err)
		}
		result.RetrievalRecipeStatus = status.RetrievalRecipeStatus
		result.Cases = scoreCases(ctx, engine, req)
		versions := map[string]int{}
		for handle := range status.Versions {
			versions[versionCode(handle)]++
		}
		result.CaseSets = map[string]CaseSetMetrics{}
		for _, caseSet := range []string{"public", "licensed"} {
			result.CaseSets[caseSet] = build.ComputeMetrics(result.Cases, caseSet, versions)
		}
		req.ProbeTargets, err = mappingProbeTargets(ctx, conn)
		if err != nil {
			return err
		}
		result.Invariant = checkInvariant(ctx, req, engine, invariantCopies{restore: restore, open: open, mutate: mutateClass}, key, status, version)
		if version == 4 {
			checkRetention(ctx, engine, req, result.Cases, &result.Invariant)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		var staticErr *build.StaticEvaluationError
		if errors.As(err, &staticErr) {
			return EvaluationResult{}, staticErr
		}
		return EvaluationResult{}, hide("evaluate restored database", err)
	}
	return result, nil
}

func verifyRestoredVersion(ctx context.Context, conn *pgx.Conn, req EvaluationRequest) (int, error) {
	row, err := releaserow.Read(ctx, conn, req.ParserTable, releaserow.Evaluation)
	if errors.Is(err, releaserow.ErrSteps) {
		return 0, fmt.Errorf("restored provenance mismatch")
	}
	if errors.Is(err, releaserow.ErrIndex) {
		return 0, fmt.Errorf("restored retrieval recipe mismatch")
	}
	if errors.Is(err, releaserow.ErrPair) {
		return 0, fmt.Errorf("restored embedding pair is not listed")
	}
	if err != nil {
		return 0, hide("verify restored release", err)
	}
	if row.Rel != req.Rel {
		return 0, fmt.Errorf("restored release mismatch")
	}
	for i, step := range row.Steps {
		name := step.Name
		expected := req.StepRecipes[name]
		if !exactjson.EqualJSON(row.Recipes[i], expected) || build.RecipeSHA256(expected) != req.RecipeHashes[name] || row.InputHashes[i] != req.InputHashes[name] {
			return 0, fmt.Errorf("restored provenance mismatch")
		}
	}
	r := row.Index.Retrieval
	if !exactjson.MatchesJSON(row.Retrieval, req.RetrievalRecipe) {
		return 0, fmt.Errorf("restored retrieval recipe mismatch")
	}
	if r.Status == "measured" {
		if req.Calibration == nil || req.CalibrationSHA256 != r.Abstention.CalibrationSHA256 || *r.Abstention.Threshold != req.Calibration.Threshold ||
			(r.Version == 4) != (req.EntitledCalibration != nil) || r.Version == 4 && *r.Abstention.EntitledThreshold != req.EntitledCalibration.Threshold {
			return 0, fmt.Errorf("restored calibration mismatch")
		}
	} else if r.Version != 2 || req.Calibration != nil || req.EntitledCalibration != nil || req.CalibrationSHA256 != "" {
		return 0, fmt.Errorf("restored calibration mismatch")
	}
	var violations int
	if err = conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM control c LEFT JOIN control_text t ON t.control_id=c.id WHERE t.control_id IS NULL)`).Scan(&violations); err != nil {
		return 0, hide("verify restored records", err)
	}
	if violations != 0 {
		return 0, fmt.Errorf("incomplete restored records")
	}
	return r.Version, nil
}

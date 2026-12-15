package build

import (
	"context"
	"encoding/json"
	"fmt"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
)

func persistCalibration(ctx context.Context, db schema.DB, dir string, record CalibrationRecord, version int, stages ...*stagedOutputs) (string, map[string]any, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return "", nil, hide("encode artifact", err)
	}
	raw = append(raw, '\n')
	if err = writeFile(dir, "calibration.json", raw, stages...); err != nil {
		return "", nil, err
	}
	hash := digest(raw)
	r := measuredRetrievalRecipe(version, record.Threshold, hash)
	if _, err = db.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, r); err != nil {
		return "", nil, hide("store measured retrieval recipe", err)
	}
	return hash, r, nil
}

func calibrateBuild(ctx context.Context, conn *pgx.Conn, dir string, d databaseInputs, opener CalibrationOpener, stage *stagedOutputs) (string, map[string]any, error) {
	if d.caseHash == "" {
		return "", bootstrapRetrievalRecipe(d.retrievalVersion), nil
	}
	if opener == nil {
		return "", nil, fmt.Errorf("calibration engine opener unavailable")
	}
	engine, closeEngine, err := opener(ctx, conn)
	if err != nil {
		return "", nil, hide("open calibration engine", err)
	}
	if closeEngine != nil {
		defer closeEngine()
	}
	r, err := CalibrateCases(ctx, engine, d.cases, d.caseHash)
	if err != nil {
		return "", nil, err
	}
	if !matchesCalibrationEngine(r, d.retrievalVersion) {
		return "", nil, fmt.Errorf("calibration engine recipe mismatch")
	}
	return persistCalibration(ctx, conn, dir, r, d.retrievalVersion, stage)
}

func validateCalibration(raw []byte, m buildManifest, caseHash string) error {
	version := m.Recipe.Version
	if !steprecipe.SupportsRetrieval(version) || !sameRecipe(m.Recipe, buildRecipeFor(version)) {
		return fmt.Errorf("build manifest mismatch")
	}
	expected := bootstrapRetrievalRecipe(version)
	if m.CalibrationSHA256 != "" {
		var r CalibrationRecord
		if digest(raw) != m.CalibrationSHA256 || json.Unmarshal(raw, &r) != nil || r.Version != 1 || !matchesCalibrationEngine(r, version) {
			return fmt.Errorf("calibration record mismatch")
		}
		if caseHash == "" || r.CaseFileSHA256 != caseHash {
			return fmt.Errorf("calibration case file mismatch")
		}
		expected = measuredRetrievalRecipe(version, r.Threshold, m.CalibrationSHA256)
	} else if caseHash != "" {
		return fmt.Errorf("calibration case file mismatch")
	}
	a, _ := json.Marshal(expected)
	b, _ := json.Marshal(m.RetrievalRecipe)
	if !equalJSON(a, b) {
		return fmt.Errorf("build retrieval recipe mismatch")
	}
	return nil
}

func matchesCalibrationEngine(record CalibrationRecord, version int) bool {
	raw, err := json.Marshal(bootstrapRetrievalRecipe(version))
	var draft steprecipe.Retrieval
	if err != nil || json.Unmarshal(raw, &draft) != nil {
		return false
	}
	return record.QueryEmbedderRecipeSHA256 == embedding.QueryRecipe1().Hash() && record.EngineRecipeSHA256 == steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())
}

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

func persistCalibration(ctx context.Context, db schema.DB, dir string, record CalibrationRecord, stages ...*stagedOutputs) (string, map[string]any, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return "", nil, hide("encode artifact", err)
	}
	raw = append(raw, '\n')
	if err = writeFile(dir, "calibration.json", raw, stages...); err != nil {
		return "", nil, err
	}
	hash := digest(raw)
	r := measuredRetrievalRecipe(record.Threshold, hash)
	if _, err = db.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, r); err != nil {
		return "", nil, hide("store measured retrieval recipe", err)
	}
	return hash, r, nil
}

func calibrateBuild(ctx context.Context, conn *pgx.Conn, dir string, d databaseInputs, opener CalibrationOpener, stage *stagedOutputs) (string, map[string]any, error) {
	if d.caseHash == "" {
		return "", bootstrapRetrievalRecipe(), nil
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
	if !matchesCalibrationEngine(r) {
		return "", nil, fmt.Errorf("calibration engine recipe mismatch")
	}
	return persistCalibration(ctx, conn, dir, r, stage)
}

func validateCalibration(raw []byte, m buildManifest, caseHash string) error {
	_, _, err := readCalibration(raw, m, caseHash)
	return err
}

func readCalibration(raw []byte, m buildManifest, caseHash string) (*CalibrationRecord, *CalibrationRecord, error) {
	if m.Recipe.Version == 4 {
		return readFourCalibration(raw, m, caseHash)
	}
	var record *CalibrationRecord
	expected := bootstrapRetrievalRecipe()
	if m.CalibrationSHA256 != "" {
		var r CalibrationRecord
		if digest(raw) != m.CalibrationSHA256 || json.Unmarshal(raw, &r) != nil || r.Version != 1 || !matchesCalibrationEngine(r) {
			return nil, nil, fmt.Errorf("calibration record mismatch")
		}
		if caseHash == "" || r.CaseFileSHA256 != caseHash {
			return nil, nil, fmt.Errorf("calibration case file mismatch")
		}
		record = &r
		expected = measuredRetrievalRecipe(r.Threshold, m.CalibrationSHA256)
	} else if caseHash != "" {
		return nil, nil, fmt.Errorf("calibration case file mismatch")
	}
	a, _ := json.Marshal(expected)
	b, _ := json.Marshal(m.RetrievalRecipe)
	if !equalJSON(a, b) {
		return nil, nil, fmt.Errorf("build retrieval recipe mismatch")
	}
	return record, nil, nil
}

func matchesCalibrationEngine(record CalibrationRecord) bool {
	raw, err := json.Marshal(bootstrapRetrievalRecipe())
	var draft steprecipe.Retrieval
	if err != nil || json.Unmarshal(raw, &draft) != nil {
		return false
	}
	return record.QueryEmbedderRecipeSHA256 == embedding.QueryRecipe1().Hash() && record.EngineRecipeSHA256 == steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())
}

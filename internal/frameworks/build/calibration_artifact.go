package build

import (
	"context"
	"encoding/json"
	"fmt"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"github.com/jackc/pgx/v5"
)

func persistCalibration(ctx context.Context, db schema.DB, dir string, d databaseInputs, pair calibrationPair, stages ...*stagedOutputs) (string, map[string]any, error) {
	var record any = pair.Public
	if d.build.Version == 4 {
		record = pair
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return "", nil, hide("encode artifact", err)
	}
	raw = append(raw, '\n')
	hash := digest(raw)
	r := measuredRetrievalRecipe(pair.Public.Threshold, hash)
	if d.build.Version == 4 {
		draft := d.retrievalDraft()
		r["version"], r["families"] = draft["version"], draft["families"]
		r["abstention"].(map[string]any)["entitled_threshold"] = pair.Entitled.Threshold
	}
	m := buildManifest{Recipe: d.build, RetrievalRecipe: r, CalibrationSHA256: hash}
	if err = validateCalibration(raw, m, d.caseHash); err != nil {
		return "", nil, fmt.Errorf("calibration engine recipe mismatch: %w", err)
	}
	if err = writeFile(dir, "calibration.json", raw, stages...); err != nil {
		return "", nil, err
	}
	if err = releaserow.SetRetrieval(ctx, db, r); err != nil {
		return "", nil, hide("store measured retrieval recipe", err)
	}
	return hash, r, nil
}

func calibrateBuild(ctx context.Context, conn *pgx.Conn, dir string, d databaseInputs, opener CalibrationOpener, stage *stagedOutputs) (string, map[string]any, error) {
	if d.caseHash == "" {
		return "", d.retrievalDraft(), nil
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
	pair := calibrationPair{Version: 2}
	pair.Public, err = CalibrateCases(ctx, engine, d.cases, d.caseHash)
	if err != nil {
		return "", nil, err
	}
	if d.build.Version == 4 {
		pair.Entitled, err = CalibrateEntitledCases(ctx, engine, d.cases, d.caseHash)
		if err != nil {
			return "", nil, err
		}
	}
	return persistCalibration(ctx, conn, dir, d, pair, stage)
}

func validateCalibration(raw []byte, m buildManifest, caseHash string) error {
	_, _, err := readCalibration(raw, m, caseHash)
	return err
}

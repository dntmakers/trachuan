package evaluate

import (
	"context"
	"errors"
	"reflect"

	"danny.vn/trachuan/internal/frameworks/build"
)

type entitledEngine = build.EntitledCalibrationEngine

func checkCalibration(ctx context.Context, engine Engine, req EvaluationRequest, version int) error {
	public, err := build.CalibrateCases(ctx, engine, req.Cases, req.CaseFileSHA256)
	if err != nil {
		return err
	}
	mismatch := errors.New("calibration record mismatch")
	if req.Calibration == nil || public.Threshold != req.Calibration.Threshold {
		return mismatch
	}
	if version != 4 {
		return nil
	}
	if req.EntitledCalibration == nil || !reflect.DeepEqual(public, *req.Calibration) {
		return mismatch
	}
	entitled, err := build.CalibrateEntitledCases(ctx, engine, req.Cases, req.CaseFileSHA256)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(entitled, *req.EntitledCalibration) {
		return mismatch
	}
	return nil
}

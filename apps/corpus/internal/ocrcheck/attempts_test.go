package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

func TestSafeError_KeepsGuardRefusalsUnchanged(t *testing.T) {
	for _, code := range []string{batchapi.CodeLockLost, batchapi.CodeReadOnly} {
		err := fmt.Errorf("%w: synthetic detail", &batchapi.ContractError{Code: code})
		got := safeError(err)
		var contract *batchapi.ContractError
		if got != err || !errors.As(got, &contract) || contract.Code != code {
			t.Fatalf("%s became %v", code, got)
		}
		if usage := errorUsage(err); usage.RequestID != "" || usage.APIStatus != 0 || usage.ErrorClass != "" || usage.ErrorType != "" || usage.APIErrorType != "" {
			t.Fatalf("%s recorded provider metadata %+v", code, usage)
		}
	}
	var api *APIError
	if !errors.As(safeError(&batchapi.ContractError{Code: batchapi.CodeGateChanged}), &api) {
		t.Fatal("a refusal that no provider call returns passed the sanitizer")
	}
	if !errors.As(safeError(context.Canceled), &api) || api.Reason != "timeout" {
		t.Fatalf("cancellation sanitized to %+v", api)
	}
}

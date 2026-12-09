package batchapi

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"
)

func TestInvocationLockKey_DerivesFromItsName(t *testing.T) {
	sum := sha256.Sum256([]byte("trachuan/batch-response/invocation"))
	if got := int64(binary.BigEndian.Uint64(sum[:8])); got != invocationLockKey || invocationLockKey == 861785302 {
		t.Fatalf("lock key %d, derived %d", invocationLockKey, got)
	}
}

func TestContractError_NamesOnlyItsCode(t *testing.T) {
	err := contractError(CodeMarkerInvalid, "marker bytes differ")
	if contractCode(err) != CodeMarkerInvalid || err.Error() != "batch response marker_invalid: marker bytes differ" {
		t.Fatalf("error %q", err)
	}
	if (&ContractError{Code: CodeLockLost}).Error() != "batch response lock_lost" {
		t.Fatal("code text changed")
	}
}

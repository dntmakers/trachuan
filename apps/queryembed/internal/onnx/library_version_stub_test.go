//go:build !ort

package onnx

import (
	"errors"
	"testing"
)

func TestLibraryVersion_NativeUnavailable(t *testing.T) {
	version, err := LibraryVersion("library")
	if version != "" || !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("LibraryVersion = %q, %v", version, err)
	}
}

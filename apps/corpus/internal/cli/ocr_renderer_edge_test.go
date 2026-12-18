package cli

import (
	"errors"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
)

func TestEdgePoppler_ReturnsConfigurationErrorWithCause(t *testing.T) {
	cause := errors.New("working directory unavailable")
	renderer, err := edgePoppler(func() (build.Config, error) { return build.Config{}, cause })
	if renderer != nil || !errors.Is(err, cause) {
		t.Fatalf("edgePoppler = %v, %v; want nil and %v", renderer, err, cause)
	}
}

func TestEdgePoppler_CarriesToolResolutionCause(t *testing.T) {
	cause := errors.New("resolve executable pdfinfo: not found")
	renderer, err := edgePoppler(func() (build.Config, error) { return build.Config{PDFInfoErr: cause}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(renderer.PDFInfoErr, cause) {
		t.Fatalf("PDFInfoErr = %v; want cause %v", renderer.PDFInfoErr, cause)
	}
}

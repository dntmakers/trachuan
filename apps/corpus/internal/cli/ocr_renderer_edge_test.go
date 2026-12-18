package cli

import (
	"errors"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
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

func TestCheckDependencies_ResolvesRendererOnlyForRunsThatRender(t *testing.T) {
	cause := errors.New("resolve working directory")
	deps := checkDependencies{config: func() (build.Config, error) { return build.Config{}, cause }}
	for _, o := range []ocrcheck.Options{{Reconcile: true}, {Abandon: "submission"}} {
		renderer, jpeg, err := deps.renderers(o)
		if err != nil || renderer != nil || jpeg != nil {
			t.Fatalf("renderers(%+v) = %v, %v, %v; want no renderer and no error", o, renderer, jpeg, err)
		}
	}
	for _, o := range []ocrcheck.Options{{}, {DryRun: true}, {Batch: true}} {
		if _, _, err := deps.renderers(o); !errors.Is(err, cause) {
			t.Fatalf("renderers(%+v) error = %v; want %v", o, err, cause)
		}
	}
}

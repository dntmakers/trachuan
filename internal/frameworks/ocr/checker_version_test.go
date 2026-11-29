package ocr

import (
	"context"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCheckerList_UnsupportedByConsumers(t *testing.T) {
	edition := registry.Framework{Code: "example", Version: "2025", Parser: "parser", OCR: &registry.OCR{SchemaVersion: 2}}
	reg := &registry.Registry{Frameworks: []registry.Framework{edition}}
	cap := registry.OCRCap{Code: "example", Version: "2025"}
	cases := []struct {
		name string
		run  func() error
	}{
		{"capture", func() error {
			_, err := captureEditionSelection(context.Background(), nil, captureEdition{edition: edition}, nil, nil, nil, nil)
			return err
		}},
		{"replay", func() error { _, err := VerifyReplay("", reg, nil); return err }},
		{"prepare", func() error {
			return prepareVisionSource(context.Background(), "", "", reg, cap, googleTermsID, nil, 0, 0, false, time.Now, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err == nil || !strings.Contains(err.Error(), "checker list not supported yet") {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

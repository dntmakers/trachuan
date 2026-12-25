//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
)

type growthPDFRuntime struct{}

func (growthPDFRuntime) RuntimeIdentity() string {
	sum := sha256.Sum256([]byte("trachuan-growth-fixture-pdf-runtime/1"))
	return fmt.Sprintf("%x", sum)
}

func (growthPDFRuntime) VerifyRuntime(context.Context) error { return nil }

func (growthPDFRuntime) Extract(_ context.Context, data []byte, layout, _ bool) (parse.PDFInputs, error) {
	if !layout {
		return parse.PDFInputs{}, fmt.Errorf("synthetic CIS parser requires layout")
	}
	return parse.PDFInputs{Layout: []string{string(data)}}, nil
}

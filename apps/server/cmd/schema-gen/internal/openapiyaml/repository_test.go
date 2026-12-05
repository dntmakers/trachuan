package openapiyaml

import (
	"bytes"
	"os"
	"testing"

	"danny.vn/trachuan/apps/server/internal/mcpapi"
)

func TestRender_RepositoryDocument(t *testing.T) {
	data, err := os.ReadFile("../../../../../../packages/schema/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out, err := render(data, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	assertPreserved(t, data, out)
	again, err := render(out, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, out) {
		t.Fatal("second run changed bytes")
	}
	err = check(out, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	err = check(out, envelopeConditionChanged())
	if err == nil {
		t.Fatal("check missed a condition-only change")
	}
}

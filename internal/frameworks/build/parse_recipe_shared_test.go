package build

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestParseRecipe_BuildOutputPassesSharedValidator(t *testing.T) {
	for _, name := range []string{"nist-oscal-800-53", "iso27002-2022-pdf", "csa-ccm-4-1-xlsx", "cis-controls-8-xlsx"} {
		t.Run(name, func(t *testing.T) {
			r, err := pdfParseRecipe(&registry.Registry{Frameworks: []registry.Framework{{Parser: name}}}, strings.Repeat("a", 64), parse.Default())
			require.NoError(t, err)
			raw, err := json.Marshal(r.Parameters)
			require.NoError(t, err)
			require.NoError(t, steprecipe.ValidateParseParameters(raw, parse.Default()))
		})
	}
}

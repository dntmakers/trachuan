package testfixture

import (
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func Recipes(table parse.Table) (steprecipe.SnapshotRecipe, steprecipe.ParseRecipe) {
	entry := table["nist-oscal-800-53"]
	return steprecipe.NewSnapshotRecipe(), steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor("nist-oscal-800-53", entry)}, "")
}

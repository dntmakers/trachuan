package testfixture

import (
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func Recipes() (steprecipe.SnapshotRecipe, steprecipe.ParseRecipe) {
	entry := parse.Default()["nist-oscal-800-53"]
	return steprecipe.NewSnapshotRecipe(), steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor("nist-oscal-800-53", entry)}, "")
}

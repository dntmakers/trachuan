package testfixture

import (
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

const MarkBodies = `UPDATE control_text SET body_blocks=CASE WHEN body='' THEN '[]'::jsonb
 ELSE jsonb_build_array(jsonb_build_object('format','text','first',0,'last',array_length(string_to_array(body,E'\n'),1)-1)) END`

func SchemaThreeSteps(table parse.Table) (steprecipe.Step, steprecipe.Step) {
	recipe := steprecipe.NewSnapshotRecipe()
	recipe.Parameters["ocr_selection"] = 2
	snapshot := steprecipe.Step{Name: recipe.Name, Version: 4, Parameters: recipe.Parameters}
	binding := steprecipe.BindingFor("nist-oscal-800-53", table["nist-oscal-800-53"])
	parameters := steprecipe.NewParseParameters([]steprecipe.Binding{binding}, "").Map()
	pages := binding.Map()
	pages["ocr_pages"] = false
	parameters["parsers"] = []any{pages}
	parameters["ocr_gate"], parameters["ocr_waivers"] = 2, 1
	parameters["schema"] = steprecipe.RecordSchema(8)
	return snapshot, steprecipe.Step{Name: "parse", Version: 8, Parameters: parameters}
}

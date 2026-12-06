package extract

import "danny.vn/trachuan/apps/corpus/internal/stage"

type bodyRecipe struct {
	Tree, HTML, Paragraphs, Headings, Mismatch, OCR, Fetch string
	Engines                                                []string
	Checker, Record                                        string
}

func (s *Stage) bodyRecipe() bodyRecipe {
	return bodyRecipe{
		Tree: "tree/1", HTML: "html-transcription/1", Paragraphs: "textparse/8",
		Headings: "heading-only/1", Mismatch: "number-mismatch/1", OCR: "ocr-store/2",
		Fetch: "fetch-document/1", Engines: s.engines, Checker: s.checker, Record: "extract-body-record/1",
	}
}

func (s *Stage) BodyRecipeHash() string { return s.bodyRecipe().hash() }

func (s *Stage) BodyRecipeHashV2() string {
	recipe := s.bodyRecipe()
	recipe.Record = "extract-body-record/2"
	return recipe.hash()
}

func (r bodyRecipe) hash() string {
	parts := []string{r.Tree, r.HTML, r.Paragraphs, r.Headings, r.Mismatch, r.OCR, r.Fetch}
	parts = append(parts, r.Engines...)
	parts = append(parts, r.Checker, r.Record)
	return stage.RecipeHash("extract-body", "1", parts...)
}

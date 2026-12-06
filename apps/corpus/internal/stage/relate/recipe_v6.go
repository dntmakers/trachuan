package relate

import (
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/retrieval"
)

const textRulesV6 = "vn-targets/6"
const numberVersionV6 = retrieval.NumberNormalizationVersion3

func (*Stage) RecipeV6(snapshot stage.Snapshot) string {
	list, _ := source.Parse(snapshot.SourceList)
	return stage.RecipeHash("relate", "vbpl-relations/1", "chinhphu-empty/1", list.RelationCodesHash(), "text_rules:"+textRulesV6, list.CentralIssuersHash(), numberVersionV6)
}

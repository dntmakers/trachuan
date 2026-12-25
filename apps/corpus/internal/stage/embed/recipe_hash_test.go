package embed

import (
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/embedding"
)

func TestStageRecipePinned(t *testing.T) {
	for _, tc := range []struct {
		input embedding.Recipe
		want  string
	}{{embedding.DocumentRecipe1(), "11496930ffabf11a1ffd3b3f31cf155f616d15ef6272a5ff35373ba917a2338d"}, {recipe(), "c207a2730d24ecd270aa68e240afd557e801d75d853633c16a18d6249a9ada08"}} {
		if got := New(nil, tc.input).Recipe(stage.Snapshot{}); got != tc.want {
			t.Errorf("stage hash %s, want %s", got, tc.want)
		}
	}
}

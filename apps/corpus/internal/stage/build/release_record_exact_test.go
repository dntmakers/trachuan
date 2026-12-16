package build

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type recipeRow struct{ recipes [4]json.RawMessage }

func (r recipeRow) Scan(dest ...any) error {
	*dest[0].(*bool) = true
	for i := 1; i < len(dest); i++ {
		*dest[i].(*[]byte) = r.recipes[i-1]
	}
	return nil
}

type recipeQuery struct{ row recipeRow }

func (q recipeQuery) QueryRow(context.Context, string, ...any) pgx.Row { return q.row }

func TestMatchReleaseRecord_RecipeNumbers(t *testing.T) {
	bad := json.RawMessage(`{"value":1.` + strings.Repeat("0", 400) + `}`)
	valid := json.RawMessage(`{"value":1}`)
	equivalent := json.RawMessage(`{"value":1.0}`)
	different := json.RawMessage(`{"value":1.00000000000000001}`)
	for _, tc := range []struct {
		name             string
		stored, expected json.RawMessage
		want             bool
	}{
		{"equivalent", valid, equivalent, true},
		{"different", valid, different, false},
		{"inadmissible both", bad, bad, false},
		{"inadmissible stored", bad, valid, false},
		{"inadmissible expected", valid, bad, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := BuildRecord{DenseRecipe: tc.expected, ChunkRecipe: valid, LexicalRecipe: valid, RetrievalRecipe: valid}
			q := recipeQuery{recipeRow{[4]json.RawMessage{tc.stored, valid, valid, valid}}}
			matched, err := matchReleaseRecord(context.Background(), q, record, true)
			if err != nil || matched != tc.want {
				t.Fatalf("matched=%t err=%v want=%t", matched, err, tc.want)
			}
		})
	}
}

package evidence

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestTreeDivergence_ComponentContractRequiresReleaseBinding(t *testing.T) {
	for _, contract := range []string{stage.ExtractRecordComponents, stage.ExtractRecordComponentsV2} {
		t.Run(contract, func(t *testing.T) {
			_, err := (treeDivergenceDetector{}).Detect(context.Background(), Inputs{Run: stage.Run{Snapshot: stage.Snapshot{ExtractRecordContract: contract}}})
			var incomplete *IncompleteError
			if !errors.As(err, &incomplete) {
				t.Fatalf("expected incomplete, got %v", err)
			}
		})
	}
}

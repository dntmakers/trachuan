package membership

import (
	"context"
	"testing"
)

func TestFinalActiveKeys_LegacySelectionNeedsNoScope(t *testing.T) {
	keys, err := FinalActiveKeys(context.Background(), nil, 42, []byte(`{"vbpl":{"selection_version":0}}`))
	if err != nil || keys != nil {
		t.Fatalf("legacy keys=%v err=%v", keys, err)
	}
}

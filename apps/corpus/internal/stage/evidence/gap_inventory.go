package evidence

import (
	"bytes"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func loadEvalGapInventory(dir, manifestHash string, inv inventory) ([]byte, error) {
	frozen, err := eval.ReadVerifiedGapInventory(dir, manifestHash)
	if err != nil {
		return nil, fmt.Errorf("verify eval gap inventory: %w", err)
	}
	return checkEvalGapInventory(frozen, inv)
}

func checkEvalGapInventory(frozen []byte, inv inventory) ([]byte, error) {
	rows := make([]store.Gap, 0, len(inv.Gaps))
	for _, row := range inv.Gaps {
		rows = append(rows, store.Gap{Stage: row.Stage, ItemKey: row.ItemKey, Kind: row.Kind, Detail: row.Detail})
	}
	current, err := eval.EncodeGapInventory(rows)
	if err != nil {
		return nil, fmt.Errorf("encode current gap inventory: %w", err)
	}
	if !bytes.Equal(frozen, current) {
		return nil, fmt.Errorf("evaluation gap inventory differs from current gaps")
	}
	return frozen, nil
}

func verifyEvalGapInventory(dir, manifestHash string, inv inventory) (string, error) {
	data, err := loadEvalGapInventory(dir, manifestHash, inv)
	if err != nil {
		return "", err
	}
	return hashPrefix + bareSHA256(data), nil
}

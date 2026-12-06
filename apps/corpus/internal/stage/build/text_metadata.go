package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func readTextMetadata(dir string) (string, map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "text.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "source_tree", nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("read text record: %w", err)
	}
	var r struct {
		TextSource string `json:"text_source"`
		Provisions []struct {
			NodeID                   string
			StartOrdinal, EndOrdinal int
			StartLine, EndLine       int
		} `json:"provisions"`
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return "", nil, fmt.Errorf("decode text record: %w", err)
	}
	locators := make(map[string]string, len(r.Provisions))
	for _, p := range r.Provisions {
		if r.TextSource == "ocr" {
			locators[p.NodeID] = fmt.Sprintf("line:%d-%d", p.StartLine, p.EndLine)
		} else {
			locators[p.NodeID] = fmt.Sprintf("block:%d-%d", p.StartOrdinal, p.EndOrdinal)
		}
	}
	return r.TextSource, locators, nil
}
func textComplete(n int, key string, gaps []InventoryGap) bool {
	if n == 0 {
		return false
	}
	for _, g := range gaps {
		if g.Stage != "extract" || g.ItemKey != key {
			continue
		}
		if stage.BodyGapIncomplete(g.Kind) {
			return false
		}
	}
	return true
}

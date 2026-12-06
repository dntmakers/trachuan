package extract

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
)

func (s *Stage) renderSelection(ctx context.Context, key string, selected selection, nodes []vbpl.Node, ocrData []byte, v1 bool) ([]provision, []stage.Gap, *textRecord, error) {
	var rows []provision
	var gaps []stage.Gap
	var record *textRecord
	var err error
	switch selected.source {
	case "source_tree":
		rows, gaps, err = extractTree(ctx, nodes)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("extract tree: %w", err)
		}
		if selected.gap != "" {
			gaps = append(gaps, stage.Gap{Kind: selected.gap, Detail: selected.reason})
		}
		if selected.extraGap != "" {
			gaps = append(gaps, stage.Gap{Kind: selected.extraGap, Detail: selected.extraReason})
		}
	case "html_transcription":
		if selected.tooLarge {
			rows = []provision{}
			gaps = []stage.Gap{{Kind: "text_limit", Detail: "file exceeds 50000000 bytes"}, {Kind: "no_tree"}}
			record = &textRecord{TextSource: selected.source, FileName: selected.name, SHA256: selected.hash}
		} else {
			rows, gaps, record = parseTranscription(selected.data, selected.name, selected.hash)
		}
	case "ocr":
		if s.ocr == nil {
			return nil, nil, nil, fmt.Errorf("OCR store is not configured")
		}
		data := ocrData
		if !v1 {
			data, err = s.ocr.ReadText(selected.entry.Text)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("read OCR text: %w", err)
			}
		}
		rows, gaps, record = parseOCR(selected, data)
	default:
		rows = []provision{}
		gaps = []stage.Gap{{Kind: "no_tree"}, {Kind: selected.gap, Detail: selected.reason}}
		record = &textRecord{TextSource: "none", Gap: selected.gap}
	}
	gaps = annotateWaiver(s.waivers.find(key), selected, record, gaps)
	if record != nil {
		record.Tree = selected.tree
	}
	return rows, gaps, record, nil
}

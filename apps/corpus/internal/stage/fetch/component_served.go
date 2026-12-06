package fetch

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/internal/releasechanges"
	"golang.org/x/text/unicode/norm"
)

func verifyServedAppendix(registration source.DOCXAppendix, proof verifiedAppendixEvidence, rows []json.RawMessage, nodes map[string]json.RawMessage) error {
	rootID := ""
	for i, unit := range proof.Units {
		p := unit.Provision
		if p.NodeID == "" {
			return fmt.Errorf("missing appendix node identity")
		}
		expected, err := json.Marshal(p)
		if err != nil {
			return err
		}
		a, err := releasechanges.CanonicalPayload(rows[i])
		if err != nil {
			return err
		}
		b, err := releasechanges.CanonicalPayload(expected)
		if err != nil || a != b {
			return fmt.Errorf("appendix unit differs from parser")
		}
		_, id, err := appendixIdentity(p.Path, registration.FileSHA256, p.Text)
		if err != nil || id != p.NodeID {
			return fmt.Errorf("appendix node identity mismatch")
		}
		var names []string
		if unit.Cells == nil {
			names = []string{"component", "text_source", "locator"}
		} else {
			names = []string{"component", "text_source", "locator", "cells"}
		}
		meta, err := bodyObject(nodes[p.NodeID], names...)
		if err != nil {
			return err
		}
		delete(nodes, p.NodeID)
		var component, textSource, locator string
		if bodyRequired(meta, "component", &component) != nil || component != registration.ID || bodyRequired(meta, "text_source", &textSource) != nil || textSource != "docx" || bodyRequired(meta, "locator", &locator) != nil || locator != unit.Locator {
			return fmt.Errorf("appendix node metadata mismatch")
		}
		if unit.Cells != nil {
			var cells []string
			var rawCells []json.RawMessage
			if bodyRequired(meta, "cells", &cells) != nil || bodyRequired(meta, "cells", &rawCells) != nil || len(cells) == 0 || !reflect.DeepEqual(cells, unit.Cells) || strings.Join(cells, " | ") != p.Text {
				return fmt.Errorf("appendix cells mismatch")
			}
			for _, cell := range rawCells {
				var value string
				if string(cell) == "null" || json.Unmarshal(cell, &value) != nil {
					return fmt.Errorf("invalid appendix cell")
				}
			}
		}
		prefix := "appendix-" + registration.ID
		if p.Kind != "other" {
			return fmt.Errorf("invalid appendix kind")
		}
		if i == 0 {
			title := strings.Join(strings.Fields(norm.NFC.String(registration.Title)), " ")
			if p.Path != prefix || p.ParentNodeID != nil || p.Heading != title || p.Text != title || p.Label != "Phụ lục "+registration.ID || unit.Locator != "file:"+registration.FileSHA256 || unit.Cells != nil {
				return fmt.Errorf("invalid appendix root")
			}
			rootID = p.NodeID
			continue
		}
		if p.ParentNodeID == nil || *p.ParentNodeID != rootID {
			return fmt.Errorf("invalid appendix parent")
		}
		if err = validateAppendixAnchor(p, unit, registration.FileSHA256, prefix); err != nil {
			return err
		}
	}
	return nil
}

func validateAppendixAnchor(p componentBodyProvision, unit verifiedAppendixUnit, fileHash, prefix string) error {
	parts := strings.Split(strings.TrimPrefix(p.Path, prefix+"/"), "/")
	if !strings.HasPrefix(p.Path, prefix+"/") {
		return fmt.Errorf("invalid appendix anchor")
	}
	if len(parts) == 1 && strings.HasPrefix(parts[0], "doan-") {
		block, ok := positiveOrdinal(strings.TrimPrefix(parts[0], "doan-"))
		if !ok || unit.Cells != nil || p.Label != "Đoạn "+block || unit.Locator != "file:"+fileHash+":block:"+block {
			return fmt.Errorf("invalid appendix paragraph")
		}
		return nil
	}
	if len(parts) == 2 && strings.HasPrefix(parts[0], "bang-") && strings.HasPrefix(parts[1], "hang-") {
		table, okTable := positiveOrdinal(strings.TrimPrefix(parts[0], "bang-"))
		row, okRow := positiveOrdinal(strings.TrimPrefix(parts[1], "hang-"))
		if !okTable || !okRow || unit.Cells == nil || p.Label != "Bảng "+table+", hàng "+row || unit.Locator != "file:"+fileHash+":table:"+table+":row:"+row {
			return fmt.Errorf("invalid appendix row")
		}
		return nil
	}
	return fmt.Errorf("invalid appendix anchor")
}

func positiveOrdinal(value string) (string, bool) {
	n, err := strconv.Atoi(value)
	return value, err == nil && n > 0 && strconv.Itoa(n) == value
}

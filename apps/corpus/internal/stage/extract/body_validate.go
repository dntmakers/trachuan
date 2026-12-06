package extract

import (
	"fmt"
	"strings"
)

func validateBodyInputs(inputs bodyInputs) error {
	roles := map[string]int{"metadata": 0, "tree": 1, "transcription": 2, "pdf": 3, "unsupported": 4}
	for index, entries := range [][]bodyInputMember{inputs.Members, inputs.Candidates} {
		if entries == nil {
			return fmt.Errorf("missing body input array")
		}
		previousRole := -1
		previousName := ""
		for _, entry := range entries {
			role, ok := roles[entry.Role]
			if !ok || entry.SourceName == "" || entry.Fields == nil || role < previousRole || (role == previousRole && strings.Compare(entry.SourceName, previousName) <= 0) {
				return fmt.Errorf("invalid body input order or identity")
			}
			previousRole, previousName = role, entry.SourceName
			if index == 1 && (role < 2 || entry.ContentSHA256 != nil) {
				return fmt.Errorf("invalid body candidate")
			}
			if index == 0 && role == 4 {
				return fmt.Errorf("unsupported member")
			}
			if entry.ContentSHA256 != nil && !validSelectionHash(*entry.ContentSHA256) {
				return fmt.Errorf("invalid body member digest")
			}
			if err := validateBodyFields(entry); err != nil {
				return err
			}
		}
	}
	for _, digest := range []*bodyInputDigest{inputs.Waiver, inputs.Mismatch} {
		if digest != nil && !validSelectionHash(digest.SHA256) {
			return fmt.Errorf("invalid body entry digest")
		}
	}
	if inputs.OCR != nil && (inputs.OCR.Engine == "" || !validSelectionHash(inputs.OCR.TextSHA256) || !validSelectionHash(inputs.OCR.CheckSHA256)) {
		return fmt.Errorf("invalid body OCR")
	}
	return nil
}

func validateBodyFields(entry bodyInputMember) error {
	fields := entry.Fields
	switch entry.Role {
	case "metadata":
		if entry.ContentSHA256 != nil {
			return fmt.Errorf("metadata carries content digest")
		}
		for key, value := range fields {
			switch key {
			case "IsConsolidated":
				if _, ok := value.(bool); !ok {
					return fmt.Errorf("invalid metadata field")
				}
			case "Number", "Title":
				if _, ok := value.(string); !ok {
					return fmt.Errorf("invalid metadata field")
				}
			default:
				return fmt.Errorf("unknown metadata field")
			}
		}
	case "tree":
		if len(fields) != 0 || entry.SourceName != "tree.json" || entry.ContentSHA256 == nil {
			return fmt.Errorf("invalid tree member")
		}
	case "transcription", "pdf", "unsupported":
		name, ok := fields["Name"].(string)
		if !ok || name != entry.SourceName {
			return fmt.Errorf("invalid file name")
		}
		want := 1
		if entry.Role != "unsupported" {
			want++
			hash, valid := fields["SHA256"].(string)
			if !valid || !validSelectionHash(hash) || (entry.ContentSHA256 != nil && *entry.ContentSHA256 != hash) {
				return fmt.Errorf("invalid file digest")
			}
		}
		if entry.Role == "transcription" {
			want++
			if size, ok := fields["Size"].(int64); !ok || size < 0 {
				return fmt.Errorf("invalid file size")
			}
		}
		if len(fields) != want || (entry.Role == "unsupported" && entry.ContentSHA256 != nil) {
			return fmt.Errorf("invalid file fields")
		}
	}
	return nil
}

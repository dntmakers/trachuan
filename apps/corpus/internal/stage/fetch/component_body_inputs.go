package fetch

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func validateComponentBodyInputs(data []byte, detector DetectorInputsV1) error {
	fields, err := bodyObject(data, "members", "candidates", "ocr", "waiver", "mismatch")
	if err != nil {
		return fmt.Errorf("body inputs: %w", err)
	}
	pdfs := make(map[string]bool)
	for _, name := range []string{"members", "candidates"} {
		var entries []json.RawMessage
		if err = bodyRequired(fields, name, &entries); err != nil || entries == nil {
			return fmt.Errorf("invalid body input %s", name)
		}
		lastRole, lastName := -1, ""
		for _, entry := range entries {
			role, source, digest, itemErr := validateBodyInputMember(entry, name == "candidates")
			if itemErr != nil {
				return itemErr
			}
			if role < lastRole || (role == lastRole && source <= lastName) {
				return fmt.Errorf("body input order")
			}
			lastRole, lastName = role, source
			if name == "members" && role == 3 && digest != "" {
				pdfs[digest] = true
			}
		}
	}
	for _, name := range []string{"waiver", "mismatch"} {
		if bytes.Equal(fields[name], []byte("null")) {
			continue
		}
		obj, objErr := bodyObject(fields[name], "sha256")
		if objErr != nil {
			return objErr
		}
		var hash string
		if err = bodyRequired(obj, "sha256", &hash); err != nil || !detectorHash(hash) {
			return fmt.Errorf("invalid body %s digest", name)
		}
	}
	if bytes.Equal(fields["ocr"], []byte("null")) {
		if detector.OCRCheck.State == "checked" {
			return fmt.Errorf("missing body OCR tuple")
		}
		return nil
	}
	ocr, err := bodyObject(fields["ocr"], "engine", "text_sha256", "check_sha256")
	if err != nil {
		return err
	}
	var engine, textHash, checkHash string
	if bodyRequired(ocr, "engine", &engine) != nil || engine == "" || bodyRequired(ocr, "text_sha256", &textHash) != nil || !detectorHash(textHash) || bodyRequired(ocr, "check_sha256", &checkHash) != nil || !detectorHash(checkHash) {
		return fmt.Errorf("invalid body OCR tuple")
	}
	detail := detector.OCRCheck.OCRCheckDetails
	if detector.OCRCheck.State != "checked" || detail == nil || engine != detail.EngineID || textHash != detail.TextSHA256 || checkHash != detail.ResultSHA256 || !pdfs[detail.PDFSHA256] {
		return fmt.Errorf("body OCR observation mismatch")
	}
	return nil
}

func validateBodyInputMember(data []byte, candidate bool) (int, string, string, error) {
	entry, err := bodyObject(data, "role", "source_name", "fields", "content_sha256")
	if err != nil {
		return 0, "", "", err
	}
	var role, name, digest string
	if bodyRequired(entry, "role", &role) != nil || bodyRequired(entry, "source_name", &name) != nil || name == "" {
		return 0, "", "", fmt.Errorf("invalid body member identity")
	}
	roles := map[string]int{"metadata": 0, "tree": 1, "transcription": 2, "pdf": 3, "unsupported": 4}
	index, ok := roles[role]
	if !ok || (candidate && index < 2) || (!candidate && index == 4) {
		return 0, "", "", fmt.Errorf("invalid body member role")
	}
	if !bytes.Equal(entry["content_sha256"], []byte("null")) {
		if bodyRequired(entry, "content_sha256", &digest) != nil || !detectorHash(digest) || candidate {
			return 0, "", "", fmt.Errorf("invalid body content digest")
		}
	}
	fields, err := detectorObjectMode(entry["fields"], true)
	if err != nil {
		return 0, "", "", err
	}
	switch role {
	case "metadata":
		if digest != "" {
			return 0, "", "", fmt.Errorf("metadata digest")
		}
		for field := range fields {
			switch field {
			case "Number", "Title":
				var value string
				if bodyRequired(fields, field, &value) != nil {
					return 0, "", "", fmt.Errorf("invalid metadata")
				}
			case "IsConsolidated":
				var value bool
				if bodyRequired(fields, field, &value) != nil {
					return 0, "", "", fmt.Errorf("invalid metadata")
				}
			default:
				return 0, "", "", fmt.Errorf("unknown metadata")
			}
		}
	case "tree":
		if name != "tree.json" || digest == "" || len(fields) != 0 {
			return 0, "", "", fmt.Errorf("invalid tree")
		}
	default:
		want := []string{"Name"}
		if role != "unsupported" {
			want = append(want, "SHA256")
		}
		if role == "transcription" {
			want = append(want, "Size")
		}
		if err = detectorFields(fields, want...); err != nil {
			return 0, "", "", err
		}
		var fileName string
		if bodyRequired(fields, "Name", &fileName) != nil || fileName != name {
			return 0, "", "", fmt.Errorf("invalid body filename")
		}
		if role != "unsupported" {
			var hash string
			if bodyRequired(fields, "SHA256", &hash) != nil || !detectorHash(hash) || (digest != "" && digest != hash) {
				return 0, "", "", fmt.Errorf("invalid body file digest")
			}
		}
		if role == "transcription" {
			var size int64
			if bodyRequired(fields, "Size", &size) != nil || size < 0 {
				return 0, "", "", fmt.Errorf("invalid body file size")
			}
		}
	}
	return index, name, digest, nil
}

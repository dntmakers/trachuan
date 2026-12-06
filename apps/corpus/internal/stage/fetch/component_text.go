package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/textparse"
)

type componentTextWaiver struct {
	Key         string `json:"key"`
	CheckSHA256 string `json:"check_sha256"`
}

type componentTextRule struct {
	Total   int `json:"total"`
	Matched int `json:"matched"`
}

type componentTextTree struct {
	Articles            int                  `json:"articles"`
	HeadingOnlyArticles int                  `json:"heading_only_articles"`
	SetAside            bool                 `json:"set_aside"`
	FailedRule          int                  `json:"failed_rule,omitempty"`
	Rule                string               `json:"rule,omitempty"`
	TreeChars           *int                 `json:"tree_chars,omitempty"`
	TranscriptionChars  *int                 `json:"transcription_chars,omitempty"`
	Rules               [5]componentTextRule `json:"rules"`
}

type componentTextPayload struct {
	Waiver       *componentTextWaiver  `json:"waiver,omitempty"`
	Tree         *componentTextTree    `json:"tree,omitempty"`
	Gap          string                `json:"gap,omitempty"`
	FileName     string                `json:"file_name"`
	SHA256       string                `json:"sha256"`
	Paragraphs   []textparse.Paragraph `json:"paragraphs"`
	Scopes       []textparse.Scope     `json:"scopes"`
	Counts       textparse.Counts      `json:"counts"`
	Provisions   []textparse.Provision `json:"provisions"`
	EngineID     string                `json:"engine_id,omitempty"`
	TextSHA256   string                `json:"text_sha256,omitempty"`
	CheckerID    string                `json:"checker_id,omitempty"`
	ResultSHA256 string                `json:"result_sha256,omitempty"`
	Flagged      *int32                `json:"flagged,omitempty"`
}

func componentTextFields(data []byte, source string, revisionTwo ...bool) (map[string]json.RawMessage, error) {
	fields, err := detectorObjectMode(data, true)
	if err != nil {
		return nil, err
	}
	if len(revisionTwo) != 0 && revisionTwo[0] {
		var selected string
		if bodyRequired(fields, "selected_text_source", &selected) != nil || selected != source {
			return nil, fmt.Errorf("selected source mismatch")
		}
	}
	payload := make(map[string]json.RawMessage)
	for name, value := range fields {
		switch name {
		case "text_source", "text_complete", "detector_inputs", "components":
		case "selected_text_source":
			if len(revisionTwo) == 0 || !revisionTwo[0] {
				return nil, fmt.Errorf("unexpected selected source")
			}
		default:
			payload[name] = value
		}
	}
	if source == "source_tree" {
		if len(payload) != 0 {
			return nil, fmt.Errorf("unexpected tree payload")
		}
		return fields, nil
	}
	if source != "none" && source != "html_transcription" && source != "ocr" {
		return nil, fmt.Errorf("invalid body source")
	}
	if source != "ocr" {
		for _, name := range []string{"engine_id", "text_sha256", "checker_id", "result_sha256", "flagged", "waiver"} {
			if _, ok := payload[name]; ok {
				return nil, fmt.Errorf("unexpected OCR payload")
			}
		}
	}
	if source != "none" {
		if _, ok := payload["gap"]; ok {
			return nil, fmt.Errorf("unexpected body gap")
		}
	}
	if source == "none" {
		if _, ok := payload["gap"]; !ok {
			return nil, fmt.Errorf("missing body gap")
		}
	}
	if source == "ocr" {
		for _, name := range []string{"engine_id", "text_sha256", "checker_id", "result_sha256", "flagged"} {
			if _, ok := payload[name]; !ok {
				return nil, fmt.Errorf("missing OCR payload")
			}
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if err = validateTextValue(encoded, reflect.TypeOf(componentTextPayload{})); err != nil {
		return nil, err
	}
	return fields, nil
}

func validateComponentSelection(fields map[string]json.RawMessage, document *Document, selection verifiedComponentSelection) error {
	if selection.Detector.OCRCheck.State == "checked" {
		details := selection.Detector.OCRCheck.OCRCheckDetails
		found := false
		if details != nil {
			for _, file := range document.Files {
				if file.SHA256 == details.PDFSHA256 {
					found = true
				}
			}
		}
		if !found {
			return fmt.Errorf("checked PDF missing from verified fetch")
		}
	}
	switch selection.Source {
	case "none":
		var gap string
		if bodyRequired(fields, "gap", &gap) != nil || gap != selection.Gap || selection.FileName != "" || selection.FileSHA256 != "" {
			return fmt.Errorf("selected gap mismatch")
		}
	case "source_tree":
		if selection.FileName != "" || selection.FileSHA256 != "" || selection.Gap != "" {
			return fmt.Errorf("invalid tree selection")
		}
	case "html_transcription", "ocr":
		var name, digest string
		if bodyRequired(fields, "file_name", &name) != nil || bodyRequired(fields, "sha256", &digest) != nil || name == "" || !detectorHash(digest) || name != selection.FileName || digest != selection.FileSHA256 || selection.Gap != "" {
			return fmt.Errorf("selected file mismatch")
		}
		found := false
		for _, file := range document.Files {
			if file.Name == name && file.SHA256 == digest {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("selected file missing from verified fetch")
		}
	default:
		return fmt.Errorf("invalid selection source")
	}
	return nil
}

func validateSelectedBodyMember(body []byte, selection verifiedComponentSelection, request componentAdmissionRequest, revisionTwo bool) error {
	role := ""
	switch selection.Source {
	case "html_transcription":
		role = "transcription"
	case "ocr":
		role = "pdf"
	default:
		return nil
	}
	var record struct {
		Inputs struct {
			Members []json.RawMessage `json:"members"`
		} `json:"inputs"`
	}
	if err := json.Unmarshal(body, &record); err != nil {
		return err
	}
	for _, raw := range record.Inputs.Members {
		var member struct {
			Role          string  `json:"role"`
			SourceName    string  `json:"source_name"`
			ContentSHA256 *string `json:"content_sha256"`
		}
		if err := json.Unmarshal(raw, &member); err != nil {
			return err
		}
		if member.Role != role || member.SourceName != selection.FileName {
			continue
		}
		if member.ContentSHA256 != nil && *member.ContentSHA256 == selection.FileSHA256 {
			return nil
		}
		if revisionTwo && role == "transcription" && member.ContentSHA256 == nil {
			ctx := request.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			return verifyOversizeTranscriptionContext(ctx, raw, selection, request.document, request.fetchDir, request.fetchHash)
		}
	}
	return fmt.Errorf("selected body member mismatch")
}

func validateTextValue(data []byte, typ reflect.Type) error {
	if typ.Kind() == reflect.Pointer {
		if bytes.Equal(data, []byte("null")) {
			return fmt.Errorf("null optional field")
		}
		return validateTextValue(data, typ.Elem())
	}
	if bytes.Equal(data, []byte("null")) {
		if typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
			return nil
		}
		return fmt.Errorf("null text field")
	}
	switch typ.Kind() {
	case reflect.Struct:
		fields, err := detectorObjectMode(data, true)
		if err != nil {
			return err
		}
		allowed := make(map[string]bool)
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			parts := strings.Split(field.Tag.Get("json"), ",")
			name := parts[0]
			if name == "" {
				name = field.Name
			}
			allowed[name] = true
			value, ok := fields[name]
			if !ok {
				if len(parts) > 1 && parts[1] == "omitempty" {
					continue
				}
				return fmt.Errorf("missing text field %s", name)
			}
			if err = validateTextValue(value, field.Type); err != nil {
				return fmt.Errorf("text field %s: %w", name, err)
			}
		}
		for name := range fields {
			if !allowed[name] {
				return fmt.Errorf("unknown text field %s", name)
			}
		}
	case reflect.Array, reflect.Slice:
		var values []json.RawMessage
		if err := json.Unmarshal(data, &values); err != nil || values == nil || (typ.Kind() == reflect.Array && len(values) != typ.Len()) {
			return fmt.Errorf("invalid text array")
		}
		for _, value := range values {
			if err := validateTextValue(value, typ.Elem()); err != nil {
				return err
			}
		}
	case reflect.Map:
		fields, err := detectorObjectMode(data, true)
		if err != nil {
			return err
		}
		for _, value := range fields {
			if err = validateTextValue(value, typ.Elem()); err != nil {
				return err
			}
		}
	default:
		value := reflect.New(typ).Interface()
		if err := json.Unmarshal(data, value); err != nil {
			return fmt.Errorf("invalid text value: %w", err)
		}
	}
	return nil
}

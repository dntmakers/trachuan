package fetch

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releasechanges"
)

type componentBodyProvision struct {
	NodeID       string  `json:"node_id"`
	ParentNodeID *string `json:"parent_node_id"`
	Kind         string  `json:"kind"`
	Label        string  `json:"label"`
	Heading      string  `json:"heading"`
	Ordinal      int     `json:"ordinal"`
	Path         string  `json:"path"`
	Text         string  `json:"text"`
}

type componentBody struct {
	Key            string                   `json:"key"`
	RecipeSHA256   string                   `json:"recipe_sha256"`
	TextSource     string                   `json:"text_source"`
	TextComplete   bool                     `json:"text_complete"`
	Provisions     []componentBodyProvision `json:"provisions"`
	Locators       map[string]string        `json:"locators"`
	Gaps           []stage.Gap              `json:"gaps"`
	DetectorInputs DetectorInputsV1         `json:"-"`
}

func decodeComponentBody(data []byte, key, recipe, digest string, selected ...string) (componentBody, error) {
	var result componentBody
	if !detectorHash(digest) || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return result, fmt.Errorf("body hash mismatch")
	}
	if err := validateComponentJSON(data, '{'); err != nil {
		return result, fmt.Errorf("invalid body JSON: %w", err)
	}
	canonical, err := releasechanges.CanonicalPayload(data)
	if err != nil || canonical != string(data) {
		return result, fmt.Errorf("invalid canonical body")
	}
	fields, err := bodyObject(data, "version", "key", "recipe_sha256", "inputs", "text_source", "text_complete", "provisions", "locators", "gaps", "detector_inputs")
	if err != nil {
		return result, err
	}
	var version int
	if err = bodyRequired(fields, "version", &version); err != nil || version != 1 {
		return result, fmt.Errorf("invalid body version")
	}
	if err = bodyRequired(fields, "key", &result.Key); err != nil || result.Key != key || key == "" {
		return componentBody{}, fmt.Errorf("body key mismatch")
	}
	if err = bodyRequired(fields, "recipe_sha256", &result.RecipeSHA256); err != nil || !detectorHash(recipe) || result.RecipeSHA256 != recipe {
		return componentBody{}, fmt.Errorf("body recipe mismatch")
	}
	if err = bodyRequired(fields, "text_source", &result.TextSource); err != nil {
		return componentBody{}, err
	}
	switch result.TextSource {
	case "none", "source_tree", "html_transcription", "ocr":
	default:
		return componentBody{}, fmt.Errorf("invalid body source")
	}
	if err = bodyRequired(fields, "text_complete", &result.TextComplete); err != nil {
		return componentBody{}, err
	}
	detectorSource := result.TextSource
	if len(selected) != 0 {
		detectorSource = selected[0]
	}
	if result.DetectorInputs, err = DecodeDetectorInputsV1(fields["detector_inputs"], detectorSource); err != nil {
		return componentBody{}, fmt.Errorf("body detector: %w", err)
	}
	if err = validateComponentBodyInputs(fields["inputs"], result.DetectorInputs); err != nil {
		return componentBody{}, err
	}
	if err = decodeBodyContent(fields, &result); err != nil {
		return componentBody{}, err
	}
	if (result.TextSource == "none") != (len(result.Provisions) == 0) || (result.TextSource == "none" && result.TextComplete) {
		return componentBody{}, fmt.Errorf("body source and provisions disagree")
	}
	return result, nil
}

func decodeBodyContent(fields map[string]json.RawMessage, result *componentBody) error {
	var rows []json.RawMessage
	if err := bodyRequired(fields, "provisions", &rows); err != nil || rows == nil {
		return fmt.Errorf("invalid body provisions")
	}
	seen := make(map[string]bool)
	for _, raw := range rows {
		row, err := bodyObject(raw, "node_id", "parent_node_id", "kind", "label", "heading", "ordinal", "path", "text")
		if err != nil {
			return err
		}
		var p componentBodyProvision
		for name, dst := range map[string]any{"node_id": &p.NodeID, "kind": &p.Kind, "label": &p.Label, "heading": &p.Heading, "ordinal": &p.Ordinal, "path": &p.Path, "text": &p.Text} {
			if err = bodyRequired(row, name, dst); err != nil {
				return err
			}
		}
		if !bytes.Equal(row["parent_node_id"], []byte("null")) {
			if err = bodyRequired(row, "parent_node_id", &p.ParentNodeID); err != nil {
				return err
			}
		}
		if p.NodeID == "" || seen[p.NodeID] || p.Ordinal < 1 || int64(p.Ordinal) > 2147483647 {
			return fmt.Errorf("invalid body node identity")
		}
		seen[p.NodeID] = true
		result.Provisions = append(result.Provisions, p)
	}
	if result.Provisions == nil {
		result.Provisions = []componentBodyProvision{}
	}
	if err := bodyRequired(fields, "locators", &result.Locators); err != nil || result.Locators == nil {
		return fmt.Errorf("invalid body locators")
	}
	for id, locator := range result.Locators {
		if !seen[id] || locator == "" {
			return fmt.Errorf("invalid body locator")
		}
	}
	var gaps []json.RawMessage
	if err := bodyRequired(fields, "gaps", &gaps); err != nil || gaps == nil {
		return fmt.Errorf("invalid body gaps")
	}
	result.Gaps = make([]stage.Gap, 0, len(gaps))
	for _, raw := range gaps {
		gap, err := bodyObject(raw, "Kind", "Detail", "Source", "Origin", "Cause", "Endpoint", "HTTPStatus", "EvidenceRef")
		if err != nil {
			return err
		}
		var g stage.Gap
		for name, dst := range map[string]any{"Kind": &g.Kind, "Detail": &g.Detail, "Source": &g.Source, "Origin": &g.Origin, "Cause": &g.Cause, "Endpoint": &g.Endpoint, "EvidenceRef": &g.EvidenceRef} {
			if err = bodyRequired(gap, name, dst); err != nil {
				return err
			}
		}
		if !bytes.Equal(gap["HTTPStatus"], []byte("null")) {
			if err = bodyRequired(gap, "HTTPStatus", &g.HTTPStatus); err != nil {
				return err
			}
		}
		if g.Kind == "" {
			return fmt.Errorf("empty body gap kind")
		}
		switch g.Kind {
		case "appendix_registration_stale", "appendix_unavailable", "appendix_unreadable":
			return fmt.Errorf("appendix failure in body report")
		}
		if err = g.Validate(); err != nil {
			return err
		}
		result.Gaps = append(result.Gaps, g)
	}
	return nil
}

func bodyObject(data []byte, names ...string) (map[string]json.RawMessage, error) {
	fields, err := detectorObjectMode(data, true)
	if err != nil {
		return nil, err
	}
	if err = detectorFields(fields, names...); err != nil {
		return nil, err
	}
	return fields, nil
}

func bodyRequired(fields map[string]json.RawMessage, name string, dst any) error {
	data, ok := fields[name]
	if !ok || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || json.Unmarshal(data, dst) != nil {
		return fmt.Errorf("invalid body field %s", name)
	}
	return nil
}

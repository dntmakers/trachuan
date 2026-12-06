package extract

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

type componentDocumentMetadata struct {
	Body       componentBodyMetadata            `json:"body"`
	Appendices []componentAppendixMetadata      `json:"appendices"`
	Provisions map[string]componentNodeMetadata `json:"provisions"`
}

type componentComposition struct {
	body                                      []byte
	text                                      map[string]any
	components                                componentDocumentMetadata
	rows                                      []provision
	gaps                                      []stage.Gap
	textBudget, provisionBudget, reportBudget componentMemberBudget
}

func prepareComponentBase(snapshot stage.Snapshot, body bodyExtract, bodyText []byte, appendices []componentAppendixMetadata, suffix []stage.Gap, limit int64) (*componentComposition, error) {
	if body.RecipeSHA256 != snapshot.DOCXAppendices.BodyRecipeSHA256 || (body.TextSource == "none") != (len(body.Provisions) == 0) || (body.TextSource == "none" && body.TextComplete) {
		return nil, fmt.Errorf("invalid body identity or source")
	}
	bodyText, err := boundedComponentJSON(json.RawMessage(bodyText), limit, false)
	if err != nil {
		return nil, err
	}
	var rawText map[string]json.RawMessage
	if err = json.Unmarshal(bodyText, &rawText); err != nil || rawText == nil {
		return nil, fmt.Errorf("invalid body text")
	}
	selectedSource := body.TextSource
	if snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
		if json.Unmarshal(rawText["text_source"], &selectedSource) != nil || selectedSource == "" || (len(body.Provisions) > 0 && selectedSource != body.TextSource) || (selectedSource == "none" && len(body.Provisions) > 0) {
			return nil, fmt.Errorf("invalid selected body source")
		}
	}
	detectorBytes, err := boundedComponentJSON(body.DetectorInputs, limit, true)
	if err != nil {
		return nil, err
	}
	if err = body.validateForSource(detectorBytes, selectedSource); err != nil {
		return nil, err
	}
	bodyBytes, err := boundedComponentJSON(body, limit, true)
	if err != nil {
		return nil, err
	}
	bodyHash := fmt.Sprintf("%x", sha256.Sum256(bodyBytes))
	observed, err := fetch.DecodeDetectorTextV1(bodyText, selectedSource)
	if err != nil || !reflect.DeepEqual(observed, body.DetectorInputs) {
		return nil, fmt.Errorf("body text observation mismatch")
	}
	for _, name := range []string{"components", "text_complete", "selected_text_source"} {
		if _, exists := rawText[name]; exists {
			return nil, fmt.Errorf("unexpected component text field")
		}
	}
	text := make(map[string]any, len(rawText)+2)
	for name, value := range rawText {
		text[name] = value
	}
	if snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
		text["selected_text_source"] = selectedSource
		text["text_source"] = body.TextSource
	}
	kinds := make(map[string]bool)
	for _, gap := range body.Gaps {
		if gap.Kind == "" || gap.Kind == "appendix_registration_stale" || gap.Kind == "appendix_unavailable" || gap.Kind == "appendix_unreadable" {
			return nil, fmt.Errorf("invalid body gap")
		}
		if err = gap.Validate(); err != nil {
			return nil, err
		}
		kinds[gap.Kind] = true
	}
	gapKinds := make([]string, 0, len(kinds))
	for kind := range kinds {
		gapKinds = append(gapKinds, kind)
	}
	sort.Strings(gapKinds)
	c := &componentComposition{body: bodyBytes, text: text, components: componentDocumentMetadata{Body: componentBodyMetadata{TextSource: body.TextSource, TextComplete: body.TextComplete, RecipeSHA256: body.RecipeSHA256, ExtractSHA256: bodyHash, GapKinds: gapKinds}, Appendices: appendices, Provisions: make(map[string]componentNodeMetadata)}}
	c.text["components"] = &c.components
	c.text["text_complete"] = body.TextComplete && len(appendices) == 0
	initialSize, err := componentJSONSize(c.text, limit)
	if err != nil {
		return nil, err
	}
	c.textBudget = componentMemberBudget{limit: limit, used: initialSize}
	for _, p := range body.Provisions {
		if p.NodeID == "" || p.Ordinal < 1 || int64(p.Ordinal) > 2147483647 {
			return nil, fmt.Errorf("invalid body provision")
		}
		if _, exists := c.components.Provisions[p.NodeID]; exists {
			return nil, fmt.Errorf("duplicate body node")
		}
		var locator *string
		if value, exists := body.Locators[p.NodeID]; exists {
			if value == "" {
				return nil, fmt.Errorf("empty body locator")
			}
			copyValue := value
			locator = &copyValue
		}
		meta := componentNodeMetadata{Component: "body", TextSource: body.TextSource, Locator: locator}
		if err = c.textBudget.addMapEntry(p.NodeID, meta, len(c.components.Provisions) > 0); err != nil {
			return nil, err
		}
		c.components.Provisions[p.NodeID] = meta
	}
	for id := range body.Locators {
		if _, exists := c.components.Provisions[id]; !exists {
			return nil, fmt.Errorf("orphan body locator")
		}
	}
	provisionSize, err := componentJSONSize(body.Provisions, limit)
	if err != nil {
		return nil, err
	}
	reportSize, err := componentJSONSize(body.Gaps, limit)
	if err != nil {
		return nil, err
	}
	c.provisionBudget = componentMemberBudget{limit: limit, used: provisionSize}
	c.reportBudget = componentMemberBudget{limit: limit, used: reportSize}
	c.rows = body.Provisions
	c.gaps = body.Gaps
	if len(suffix) > 0 {
		c.gaps = append([]stage.Gap{}, body.Gaps...)
	}
	for _, gap := range suffix {
		comma := int64(0)
		if len(c.gaps) > 0 {
			comma = 1
		}
		if err = c.reportBudget.addJSON(gap, comma); err != nil {
			return nil, err
		}
		c.gaps = append(c.gaps, gap)
	}
	return c, nil
}

func (c *componentComposition) finish(limit int64) (componentArtifact, error) {
	var result componentArtifact
	var err error
	result.Text, err = boundedComponentJSON(c.text, limit, false)
	if err != nil {
		return componentArtifact{}, err
	}
	result.Provisions, err = boundedComponentJSON(c.rows, limit, false)
	if err != nil {
		return componentArtifact{}, err
	}
	result.Report, err = boundedComponentJSON(c.gaps, limit, false)
	if err != nil {
		return componentArtifact{}, err
	}
	result.Body = c.body
	return result, nil
}

func serializeComponentBase(snapshot stage.Snapshot, body bodyExtract, bodyText []byte, appendices []componentAppendixMetadata, suffix []stage.Gap, limit int64) (componentArtifact, error) {
	composition, err := prepareComponentBase(snapshot, body, bodyText, appendices, suffix, limit)
	if err != nil {
		return componentArtifact{}, err
	}
	return composition.finish(limit)
}

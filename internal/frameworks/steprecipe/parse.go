package steprecipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/pdftext"
)

const ParseVersion = 5

type Binding struct {
	ID               string `json:"id"`
	Revision         string `json:"revision"`
	Layout           bool   `json:"layout"`
	BBox             bool   `json:"bbox"`
	SourceSHA        string `json:"source_sha256"`
	EditionCode      string `json:"edition_code,omitempty"`
	EditionVersion   string `json:"edition_version,omitempty"`
	AmendsCode       string `json:"amends_code,omitempty"`
	AmendsVersion    string `json:"amends_version,omitempty"`
	Replacement      int    `json:"replacement"`
	ReplacementCount int    `json:"replacement_count"`
}

func BindingFor(id string, entry parse.PDFParser) Binding {
	return Binding{ID: id, Revision: entry.Revision, Layout: entry.Layout, BBox: entry.BBox, SourceSHA: entry.SourceSHA, EditionCode: entry.EditionCode, EditionVersion: entry.EditionVersion, AmendsCode: entry.AmendsCode, AmendsVersion: entry.AmendsVersion, Replacement: int(entry.Replacement), ReplacementCount: entry.ReplacementCount}
}

type ParseParameters struct {
	Schema           string    `json:"schema"`
	Normalization    string    `json:"csa_normalization"`
	ExtractorVersion string    `json:"pdf_extractor_version"`
	LayoutFlags      []string  `json:"pdf_layout_flags"`
	BBoxFlags        []string  `json:"pdf_bbox_flags"`
	Parsers          []Binding `json:"parsers"`
	RuntimeSHA       string    `json:"pdf_runtime_sha256,omitempty"`
}

type ParseRecipe struct {
	Name       string          `json:"name"`
	Version    int             `json:"version"`
	Parameters ParseParameters `json:"parameters"`
}

func NewParseParameters(bindings []Binding, identity string) ParseParameters {
	if bindings == nil {
		bindings = []Binding{}
	}
	return ParseParameters{Schema: controlsOne, Normalization: "trim-replace-linebreaks/1", ExtractorVersion: pdftext.Version, LayoutFlags: pdftext.LayoutFlags(), BBoxFlags: pdftext.BBoxFlags(), Parsers: bindings, RuntimeSHA: identity}
}
func NewParseRecipe(bindings []Binding, identity string) ParseRecipe {
	return ParseRecipe{Name: "parse", Version: ParseVersion, Parameters: NewParseParameters(bindings, identity)}
}
func structMap(value any) map[string]any {
	v := reflect.ValueOf(value)
	t := v.Type()
	out := make(map[string]any, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		tag := strings.Split(t.Field(i).Tag.Get("json"), ",")
		field := v.Field(i)
		if len(tag) > 1 && tag[1] == "omitempty" && field.IsZero() {
			continue
		}
		if bindings, ok := field.Interface().([]Binding); ok {
			values := make([]map[string]any, 0, len(bindings))
			for _, b := range bindings {
				values = append(values, structMap(b))
			}
			out[tag[0]] = values
		} else {
			out[tag[0]] = field.Interface()
		}
	}
	return out
}
func (b Binding) Map() map[string]any { return structMap(b) }
func (p ParseParameters) BaseMap() map[string]any {
	m := structMap(p)
	delete(m, "parsers")
	delete(m, "pdf_runtime_sha256")
	return m
}
func (p ParseParameters) Map() map[string]any { return structMap(p) }
func requiredStruct(raw map[string]json.RawMessage, value any) bool {
	t := reflect.TypeOf(value)
	for i := 0; i < t.NumField(); i++ {
		tag := strings.Split(t.Field(i).Tag.Get("json"), ",")
		if len(tag) > 1 && tag[1] == "omitempty" {
			continue
		}
		if !required(raw, tag[0]) {
			return false
		}
	}
	return true
}
func required(raw map[string]json.RawMessage, keys ...string) bool {
	for _, k := range keys {
		v, ok := raw[k]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return false
		}
	}
	return true
}
func ValidateParseParameters(raw []byte, table parse.Table) error {
	return validateParseParameters(raw, table, controlsOne)
}

func validateParseParameters(raw []byte, table parse.Table, record string) error {
	invalid := func() error { return fmt.Errorf("invalid parse recipe") }
	if !exactjson.ValidRecipe(raw) {
		return invalid()
	}
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return invalid()
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || !requiredStruct(fields, ParseParameters{}) {
		return invalid()
	}
	var p ParseParameters
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF {
		return invalid()
	}
	want := NewParseParameters(nil, "")
	if p.Schema != record || p.Normalization != want.Normalization || (p.ExtractorVersion != "26.11.0" && p.ExtractorVersion != want.ExtractorVersion) || !reflect.DeepEqual(p.LayoutFlags, want.LayoutFlags) || !reflect.DeepEqual(p.BBoxFlags, want.BBoxFlags) {
		return invalid()
	}
	var rawBindings []map[string]json.RawMessage
	if json.Unmarshal(fields["parsers"], &rawBindings) != nil || len(rawBindings) == 0 || len(rawBindings) != len(p.Parsers) {
		return invalid()
	}
	hash := regexp.MustCompile(`^[0-9a-f]{64}$`)
	pdf := false
	sources := make(map[string]bool)
	previous := ""
	for i, b := range p.Parsers {
		if !requiredStruct(rawBindings[i], Binding{}) || b.ID == "" || b.ID <= previous || b.Revision == "" {
			return invalid()
		}
		previous = b.ID
		entry, ok := table.Requirements(b.ID)
		expected := BindingFor(b.ID, entry)
		if !ok || b.SourceSHA != expected.SourceSHA || b.EditionCode != expected.EditionCode || b.EditionVersion != expected.EditionVersion || b.AmendsCode != expected.AmendsCode || b.AmendsVersion != expected.AmendsVersion {
			return invalid()
		}
		if (entry.CitationScheme == "cis-benchmark" || b.ID == "cis-controls-8-xlsx") && !readableParseBinding(b, expected) {
			return invalid()
		}
		if b.SourceSHA != "" {
			if !hash.MatchString(b.SourceSHA) || sources[b.SourceSHA] {
				return invalid()
			}
			sources[b.SourceSHA] = true
		}
		if b.Layout || b.BBox {
			pdf = true
		}
		if b.Replacement == 0 {
			if b.ReplacementCount != 0 {
				return invalid()
			}
		} else if b.Replacement != 7 || !b.BBox || b.ReplacementCount <= 0 {
			return invalid()
		}
	}
	_, present := fields["pdf_runtime_sha256"]
	if pdf {
		if !required(fields, "pdf_runtime_sha256") || !hash.MatchString(p.RuntimeSHA) {
			return invalid()
		}
	} else if present {
		return invalid()
	}
	encoded, err := json.Marshal(p.Map())
	if err != nil || !bytes.Equal(canonical, encoded) {
		return invalid()
	}
	return nil
}

func ValidateParseRecipeWithTable(raw []byte, table parse.Table) error {
	invalid := func() error { return fmt.Errorf("invalid parse recipe") }
	if !exactjson.ValidRecipe(raw) {
		return invalid()
	}
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return invalid()
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || !requiredStruct(fields, ParseRecipe{}) {
		return invalid()
	}
	var header struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return invalid()
	}
	if gate := OCRGate(header.Version); header.Name == "parse" && gate != 0 {
		if len(fields) != 3 {
			return invalid()
		}
		return validateParseOCR(fields["parameters"], table, strconv.Itoa(gate), RecordSchema(header.Version))
	}
	var p ParseRecipe
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.Name != "parse" || p.Version != ParseVersion {
		return invalid()
	}
	for _, binding := range p.Parameters.Parsers {
		entry, ok := table.Requirements(binding.ID)
		if !ok || !readableParseBinding(binding, BindingFor(binding.ID, entry)) {
			return invalid()
		}
	}
	if ValidateParseParameters(fields["parameters"], table) != nil {
		return invalid()
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return invalid()
	}
	encoded, err = exactjson.CanonicalJSON(encoded)
	if err != nil || !bytes.Equal(canonical, encoded) {
		return invalid()
	}
	return nil
}

func validateParseOCR(raw []byte, table parse.Table, gate, record string) error {
	invalid := func() error { return fmt.Errorf("invalid parse recipe") }
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return invalid()
	}
	for name, want := range map[string]string{"ocr_gate": gate, "ocr_waivers": "1"} {
		if string(fields[name]) != want {
			return invalid()
		}
		delete(fields, name)
	}
	var bindings []map[string]json.RawMessage
	if json.Unmarshal(fields["parsers"], &bindings) != nil {
		return invalid()
	}
	for _, binding := range bindings {
		var id string
		var ocr bool
		v, ok := binding["ocr_pages"]
		if !ok || (string(v) != "true" && string(v) != "false") || json.Unmarshal(v, &ocr) != nil || json.Unmarshal(binding["id"], &id) != nil {
			return invalid()
		}
		entry, ok := table.Requirements(id)
		if !ok || ocr != entry.OCRPages {
			return invalid()
		}
		if ocr && (string(binding["layout"]) != "false" || string(binding["bbox"]) != "false") {
			return invalid()
		}
		delete(binding, "ocr_pages")
		encoded, marshalErr := json.Marshal(binding)
		var actual Binding
		if marshalErr != nil || json.Unmarshal(encoded, &actual) != nil || !readableParseBinding(actual, BindingFor(id, entry)) {
			return invalid()
		}
	}
	var err error
	fields["parsers"], err = json.Marshal(bindings)
	if err != nil {
		return invalid()
	}
	normalized, err := json.Marshal(fields)
	if err != nil || validateParseParameters(normalized, table, record) != nil {
		return invalid()
	}
	return nil
}

func readableParseBinding(actual, current Binding) bool {
	if actual == current {
		return true
	}
	switch current.ID {
	case "cisbenchgcpfoundation-v5-0-1-pdf":
		if current.Revision != "4" || actual.Revision != "1" && actual.Revision != "2" && actual.Revision != "3" {
			return false
		}
	case "csa-ccm-4-1-xlsx", "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchazurefoundations-v7-0-0-pdf", "cisbenchocifoundations-v3-1-2-pdf":
		if current.Revision != "2" || actual.Revision != "1" {
			return false
		}
	default:
		return false
	}
	current.Revision = actual.Revision
	return actual == current
}

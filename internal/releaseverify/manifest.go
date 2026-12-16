package releaseverify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"danny.vn/trachuan/internal/corpuscompat"
	"danny.vn/trachuan/internal/exactjson"
)

type Kind string

const (
	Law        Kind = "law"
	Frameworks Kind = "frameworks"
	Image      Kind = "image"
)

var ErrUnsupportedKind = errors.New("unsupported release kind")

type Manifest map[string]any

func DecodeManifestJSON(data []byte) (Manifest, error) {
	return decodeManifestJSON(data, false)
}

func decodeManifestJSON(data []byte, limitIntegers bool) (Manifest, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := readValueDepth(d, 0, limitIntegers)
	if err != nil {
		return nil, errors.New("invalid manifest JSON")
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, errors.New("invalid manifest JSON")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("invalid manifest")
	}
	return Manifest(object), nil
}

func parseManifest(data []byte, kind Kind, country, rel string) (Manifest, error) {
	if kind == Image {
		return imageManifestFor(data, country, rel)
	}
	if kind != Law && kind != Frameworks {
		return nil, ErrUnsupportedKind
	}
	if len(data) == 0 || len(data) > 1024*1024 {
		return nil, errors.New("invalid manifest size")
	}
	if kind == Law {
		if err := exactjson.CheckRecipeEnvelope(data, 900, false, []string{"recipes", "dense"}, []string{"recipes", "chunk"}, []string{"recipes", "lexical"}, []string{"recipes", "retrieval"}); err != nil {
			return nil, invalid()
		}
	}
	m, err := decodeManifestJSON(data, true)
	if err != nil {
		return nil, err
	}
	out, err := canonical(map[string]any(m))
	if err != nil || !bytes.Equal(out, data) {
		return nil, errors.New("noncanonical manifest")
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		return nil, errors.New("invalid embedded policy")
	}
	if kind == Law {
		err = validateLaw(m, country, rel, p)
	} else {
		err = validateFrameworks(m, country, rel, p)
	}
	if err != nil {
		return nil, err
	}
	return Manifest(m), nil
}

func readValue(d *json.Decoder) (any, error) {
	return readValueDepth(d, 0, true)
}

func readValueDepth(d *json.Decoder, depth int, limitIntegers bool) (any, error) {
	if depth > 900 {
		return nil, errors.New("JSON nesting limit")
	}
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	if number, ok := tok.(json.Number); ok && limitIntegers {
		value := string(number)
		if !strings.ContainsAny(value, ".eE") && len(strings.TrimPrefix(value, "-")) > 4300 {
			return nil, errors.New("JSON integer too long")
		}
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch delim {
	case '{':
		m := map[string]any{}
		for d.More() {
			k, tokenErr := d.Token()
			if tokenErr != nil {
				return nil, tokenErr
			}
			key, ok := k.(string)
			if !ok {
				return nil, errors.New("invalid key")
			}
			if _, exists := m[key]; exists {
				return nil, errors.New("duplicate key")
			}
			v, valueErr := readValueDepth(d, depth+1, limitIntegers)
			if valueErr != nil {
				return nil, valueErr
			}
			m[key] = v
		}
		_, err = d.Token()
		return m, err
	case '[':
		a := []any{}
		for d.More() {
			v, valueErr := readValueDepth(d, depth+1, limitIntegers)
			if valueErr != nil {
				return nil, valueErr
			}
			a = append(a, v)
		}
		_, err = d.Token()
		return a, err
	default:
		return nil, errors.New("unexpected delimiter")
	}
}

func fields(v any, required, optional string) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	allowed := map[string]bool{}
	for _, k := range strings.Fields(required) {
		allowed[k] = true
		if _, ok := m[k]; !ok {
			return nil, false
		}
	}
	for _, k := range strings.Fields(optional) {
		allowed[k] = true
	}
	for k := range m {
		if !allowed[k] {
			return nil, false
		}
	}
	return m, true
}
func matches(v any, pattern string) bool {
	s, ok := v.(string)
	return ok && regexp.MustCompile("^(?:"+pattern+")$").MatchString(s)
}
func positive(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	return matches(string(n), `[1-9][0-9]*`)
}
func release(v any) bool {
	s, ok := v.(string)
	if !ok || !matches(s, `[0-9]{8}(?:_[1-9][0-9]*)?`) || s[:4] == "0000" {
		return false
	}
	_, err := time.Parse("20060102", s[:8])
	return err == nil
}
func invalid() error { return errors.New("invalid law manifest") }
func validateLaw(m map[string]any, country, rel string, p policy) error {
	if _, ok := fields(m, "kind version repository commit country rel database sequence previous dump report build_artifact_sha256 schema_version extensions recipes", "heading_review heading_evidence evidence changes_projection"); !ok {
		return invalid()
	}
	repo, ok := m["repository"].(string)
	if _, accepted := p.corpusIdentity[repo]; !ok || !accepted {
		return invalid()
	}
	if m["kind"] != "trachuan.corpus-release" || m["version"] != json.Number("1") || m["country"] != "vn" || country != "vn" || m["rel"] != rel || !release(m["rel"]) || !release(m["previous"]) || m["database"] != "corpus_vn_"+rel || !matches(m["commit"], `[0-9a-f]{40}`) || !positive(m["sequence"]) {
		return invalid()
	}
	schema, ok := m["schema_version"].(json.Number)
	if !ok {
		return invalid()
	}
	n, err := strconv.Atoi(string(schema))
	if err != nil {
		return invalid()
	}
	compat, err := corpuscompat.LookupLaw(n)
	if err != nil {
		return invalid()
	}
	_, heading := m["heading_evidence"]
	_, evidence := m["evidence"]
	projection, present := m["changes_projection"]
	if heading != (n >= 8) || present != (len(compat.ProjectionVersions) > 0) || (len(compat.ProjectionVersions) > 0 && !evidence) {
		return invalid()
	}
	if present {
		obj, valid := fields(projection, "version sha256", "")
		if !valid || !hash(obj["sha256"]) {
			return invalid()
		}
		projectionVersion, valid := obj["version"].(json.Number)
		if !valid {
			return invalid()
		}
		accepted := false
		for _, version := range compat.ProjectionVersions {
			accepted = accepted || projectionVersion == json.Number(strconv.Itoa(version))
		}
		if !accepted {
			return invalid()
		}
	}
	dump, ok := fields(m["dump"], "object sha256 size", "")
	if !ok || dump["object"] != "vn/"+rel+"/corpus.dump" || !hash(dump["sha256"]) || !positive(dump["size"]) {
		return invalid()
	}
	report, ok := fields(m["report"], "sha256 quality_pass", "")
	if !ok || report["quality_pass"] != true || !hash(report["sha256"]) || !hash(m["build_artifact_sha256"]) {
		return invalid()
	}
	ext, ok := fields(m["extensions"], "vector ltree", "")
	if !ok || !matches(ext["vector"], `[0-9]+(?:\.[0-9]+)+`) || !matches(ext["ltree"], `[0-9]+(?:\.[0-9]+)+`) {
		return invalid()
	}
	recipes, ok := fields(m["recipes"], "dense chunk lexical retrieval", "")
	if !ok {
		return invalid()
	}
	for _, v := range recipes {
		obj, ok := v.(map[string]any)
		if !ok || len(obj) == 0 {
			return invalid()
		}
		raw, err := json.Marshal(obj)
		if err != nil || !exactjson.ValidRecipe(raw) {
			return invalid()
		}
	}
	if !hash(recipes["dense"].(map[string]any)["query_hash"]) {
		return invalid()
	}
	if err := validateOptional(m); err != nil {
		return fmt.Errorf("law manifest: %w", err)
	}
	return nil
}
func hash(v any) bool { return matches(v, `[0-9a-f]{64}`) }
func validateOptional(m map[string]any) error {
	for _, key := range []string{"heading_evidence", "heading_review"} {
		if v, ok := m[key]; ok {
			req := "projection scan_sha256 exclusions_sha256"
			if key == "heading_review" {
				req += " reviewer date"
			}
			o, ok := fields(v, req, "")
			if !ok || o["projection"] != json.Number("1") || !hash(o["scan_sha256"]) || !hash(o["exclusions_sha256"]) {
				return invalid()
			}
			if key == "heading_review" {
				s, ok := o["date"].(string)
				if !ok || !matches(s, `[0-9]{4}-[0-9]{2}-[0-9]{2}`) || strings.HasPrefix(s, "0000") {
					return invalid()
				}
				if _, err := time.Parse("2006-01-02", s); err != nil || !matches(o["reviewer"], `[a-z][a-z0-9_-]{0,63}`) {
					return invalid()
				}
			}
		}
	}
	if v, ok := m["evidence"]; ok {
		o, ok := fields(v, "findings_sha256 identity_sha256 changes_sha256", "")
		if !ok {
			return invalid()
		}
		for _, v := range o {
			if !hash(v) {
				return invalid()
			}
		}
	}
	return nil
}

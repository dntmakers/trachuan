package releaseverify

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func validateFrameworks(m map[string]any, country, rel string, p policy) error {
	bad := errors.New("invalid frameworks manifest")
	if _, ok := fields(m, "kind version corpus_kind repository commit rel database sequence previous dump report build_artifact_sha256 schema_version extensions recipes counts downstream", ""); !ok {
		return bad
	}
	repo, ok := m["repository"].(string)
	if !ok || p.frameworksIdentity[repo] == "" || country != "" || m["kind"] != "trachuan.corpus-release" || m["version"] != json.Number("1") || m["corpus_kind"] != "frameworks" || m["rel"] != rel || !ValidFrameworksRelease(rel) || (m["previous"] != nil && !validFrameworksPrevious(m["previous"])) || m["database"] != "frameworks_"+rel || !matches(m["commit"], `[0-9a-f]{40}`) || !positive(m["sequence"]) {
		return bad
	}
	if m["schema_version"] != json.Number("2") {
		return bad
	}
	dump, ok := fields(m["dump"], "object sha256 size", "")
	if !ok || dump["object"] != "frameworks/"+rel+"/frameworks.dump" || !hash(dump["sha256"]) || !positive(dump["size"]) {
		return bad
	}
	report, ok := fields(m["report"], "sha256 quality_pass", "")
	if !ok || report["quality_pass"] != true || !hash(report["sha256"]) || !hash(m["build_artifact_sha256"]) {
		return bad
	}
	ext, ok := fields(m["extensions"], "vector ltree", "")
	if !ok || !matches(ext["vector"], `[0-9]+(?:\.[0-9]+)+`) || !matches(ext["ltree"], `[0-9]+(?:\.[0-9]+)+`) {
		return bad
	}
	counts, ok := fields(m["counts"], "versions controls", "")
	if !ok || !positive(counts["versions"]) || !positive(counts["controls"]) {
		return bad
	}
	down, ok := fields(m["downstream"], "version identity_sha256 changes_sha256", "")
	if !ok || down["version"] != json.Number("1") || !hash(down["identity_sha256"]) || !hash(down["changes_sha256"]) || !frameworkRecipes(m["recipes"]) {
		return bad
	}
	return nil
}

func ValidFrameworksRelease(rel string) bool {
	return release(rel) && matches(rel, `[0-9]{8}(?:_[1-9][0-9]?)?`)
}
func validFrameworksPrevious(v any) bool { s, ok := v.(string); return ok && ValidFrameworksRelease(s) }

type shape map[string]any

func frameworkRecipes(value any) bool {
	text := "text"
	integer := "integer"
	number := "number"
	digest := "hash"
	boolean := "bool"
	embedding := shape{"model": text, "revision": text, "resolved_revision": "commit", "tokenizer_revision": "commit", "tokenizer_sha256": digest, "weights_sha256": digest, "dimensions": integer, "pooling": text, "normalization": text, "input": text, "runtime": text, "backend": text, "precision": text, "token_cap": integer, "special_tokens": boolean, "truncation": boolean, "language": text, "tokenizer_library": text, "runtime_library": text}
	schema := shape{
		"dense":     shape{"version": json.Number("1"), "model": text, "dimensions": integer, "document": embedding, "document_hash": digest, "query": embedding, "query_hash": digest},
		"chunk":     shape{"name": "=chunk", "version": json.Number("1"), "parameters": shape{"limit": integer, "prefix_format_version": integer, "schema": "=chunks/1"}},
		"lexical":   shape{"version": json.Number("1"), "algorithm": text, "input": text, "normalization": text, "tokenizer": text, "hash": text, "dimensions": integer, "k1": number, "b": number, "query": text, "collision": text},
		"retrieval": shape{"version": json.Number("2"), "status": "=measured", "dense_depth": integer, "lexical_depth": integer, "rrf": shape{"k": integer, "dense_weight": number, "lexical_weight": number, "routed_lexical_weight": number}, "abstention": shape{"statistic": text, "threshold": number, "status": "=measured", "calibration_sha256": digest}, "source": shape{"release": text, "recipe_version": integer, "calibration_sha256": digest}},
	}
	recipes, _ := value.(map[string]any)
	retrieval, _ := recipes["retrieval"].(map[string]any)
	if retrieval["version"] == json.Number("4") {
		schema["retrieval"] = "retrieval-four"
	}
	return checkShape(value, schema)
}
func checkShape(value any, expected any) bool {
	switch spec := expected.(type) {
	case shape:
		m, ok := value.(map[string]any)
		if !ok || len(m) != len(spec) {
			return false
		}
		for k, v := range spec {
			item, exists := m[k]
			if !exists || !checkShape(item, v) {
				return false
			}
		}
		return true
	case json.Number:
		n, ok := value.(json.Number)
		return ok && n == spec
	case string:
		switch spec {
		case "retrieval-four":
			raw, err := json.Marshal(value)
			if err != nil {
				return false
			}
			r, err := steprecipe.DecodeRetrieval(raw)
			return err == nil && r.Version == 4 && r.Status == "measured"
		case "text":
			return matches(value, `[ -~]{1,200}`)
		case "hash":
			return hash(value)
		case "commit":
			return matches(value, `[0-9a-f]{40}`)
		case "bool":
			_, ok := value.(bool)
			return ok
		case "integer":
			n, ok := value.(json.Number)
			return ok && matches(string(n), `(?:0|[1-9][0-9]*)`)
		case "number":
			n, ok := value.(json.Number)
			if !ok {
				return false
			}
			f, err := strconv.ParseFloat(string(n), 64)
			if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
				return false
			}
			if !strings.ContainsAny(string(n), ".eE") {
				original, ok := new(big.Int).SetString(string(n), 10)
				if !ok {
					return false
				}
				decoded, _ := new(big.Float).SetFloat64(f).Int(nil)
				return original.Cmp(decoded) == 0
			}
			return true
		default:
			s, ok := value.(string)
			return ok && strings.HasPrefix(spec, "=") && s == strings.TrimPrefix(spec, "=")
		}
	}
	return false
}

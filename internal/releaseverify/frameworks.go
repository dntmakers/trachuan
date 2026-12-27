package releaseverify

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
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
	if !supportedFrameworksSchema(m["schema_version"]) {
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
func supportedFrameworksSchema(value any) bool {
	return slices.ContainsFunc(schema.SupportedSchemaVersions(), func(version int) bool {
		return value == json.Number(strconv.Itoa(version))
	})
}
func validFrameworksPrevious(v any) bool { s, ok := v.(string); return ok && ValidFrameworksRelease(s) }

func frameworkRecipes(value any) bool {
	fields, ok := fields(value, "dense chunk lexical retrieval", "")
	if !ok {
		return false
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return false
	}
	var recipes map[string]json.RawMessage
	if json.Unmarshal(raw, &recipes) != nil {
		return false
	}
	if _, err = steprecipe.DecodeStep("chunk", recipes["chunk"], nil); err != nil {
		return false
	}
	index, err := steprecipe.DecodeIndex(recipes["dense"], recipes["lexical"], recipes["retrieval"])
	return err == nil && index.Retrieval.Status == "measured"
}

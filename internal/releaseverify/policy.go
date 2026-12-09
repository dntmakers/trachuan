package releaseverify

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type policy struct {
	activationRecordVersion int
	repositories            []string
	corpusIdentity          map[string]string
	frameworksIdentity      map[string]string
	frameworksRepository    string
	issuer                  string
	corpusRepository        string
	releaseBucket           string
	releaseNamespace        string
	region                  string
	releaseRepository       string
	releaseIdentity         map[string]string
	images                  map[string]map[string]string
	upstream                map[string]string
}

func parsePolicy(data []byte) (policy, error) {
	var result policy
	bad := errors.New("invalid deploy policy")
	if len(data) == 0 || len(data) > 1024*1024 || !utf8.Valid(data) || !validPolicySurrogates(data) {
		return result, bad
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return result, bad
	}
	if _, err = d.Token(); err != io.EOF {
		return result, bad
	}
	m, ok := fields(v, "version repositories release_repository rollback_repository release_identity build_identity rollback_identity issuer workflow_path images upstream extensions sigstore_trust_root vault_id region secrets corpus_repository corpus_identity release_namespace release_bucket", "release_floor frameworks sigstore_root activation_record_version")
	if !ok || m["version"] != json.Number("1") {
		return result, bad
	}
	result.activationRecordVersion = 1
	if version, exists := m["activation_record_version"]; exists {
		switch version {
		case json.Number("1"):
		case json.Number("2"):
			result.activationRecordVersion = 2
		default:
			return result, bad
		}
	}
	if floor, exists := m["release_floor"]; exists && !positive(floor) {
		return result, bad
	}
	if !matches(m["vault_id"], `ocid1\.vault\.[A-Za-z0-9_.-]+`) || !matches(m["region"], `[a-z]+-[a-z]+-[0-9]+`) || m["sigstore_trust_root"] != "cosign-v3.1.4" {
		return result, bad
	}
	if value, exists := m["sigstore_root"]; exists {
		root, valid := fields(value, "sha256", "")
		if !valid || !matches(root["sha256"], `[0-9a-f]{64}`) {
			return result, bad
		}
	}
	legacySecrets := []string{"google_client_secret", "smtp_username", "smtp_password", "account_keys", "server_frameworks_key", "postgres_password", "auth_db_password", "corpus_reader_password", "activator_db_password", "backup_s3_key", "backup_s3_key_secret"}
	expandedSecrets := append(append([]string{}, legacySecrets...), "auth_admin_portal_db_password", "server_admin_owner_email", "cloudflared_tunnel_token")
	runtimeSecrets := append(append([]string{}, expandedSecrets...), "auth_runtime_db_password")
	if !stringSet(m["secrets"], legacySecrets) && !stringSet(m["secrets"], expandedSecrets) && !stringSet(m["secrets"], runtimeSecrets) {
		return result, bad
	}
	raw, ok := m["repositories"].([]any)
	if !ok || len(raw) < 1 || len(raw) > 2 {
		return result, bad
	}
	seen := map[string]bool{}
	for _, item := range raw {
		s, isString := item.(string)
		if !isString || !matches(s, `[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+`) || seen[s] {
			return result, bad
		}
		seen[s] = true
		result.repositories = append(result.repositories, s)
	}
	for _, name := range []string{"release_identity", "build_identity", "rollback_identity", "corpus_identity"} {
		identities, valid := keyedIdentities(m[name], result.repositories)
		if !valid {
			return result, bad
		}
		if name == "corpus_identity" {
			result.corpusIdentity = identities
		}
		if name == "release_identity" {
			result.releaseIdentity = identities
		}
	}
	images, ok := m["images"].(map[string]any)
	if !ok || len(images) != len(result.repositories) {
		return result, bad
	}
	for _, repo := range result.repositories {
		block, valid := fields(images[repo], "server web queryembed postgres", "")
		if !valid {
			return result, bad
		}
		prefix := regexp.QuoteMeta(strings.Split(repo, "/")[0])
		for _, image := range block {
			if !matches(image, `ghcr\.io/`+prefix+`/[a-z0-9_./-]+`) {
				return result, bad
			}
		}
		result.images = keyedStrings(result.images, repo, block)
	}
	upstream, ok := fields(m["upstream"], "caddy", "cloudflared")
	if !ok || upstream["caddy"] != "docker.io/library/caddy" {
		return result, bad
	}
	if connector, exists := upstream["cloudflared"]; exists && connector != "docker.io/cloudflare/cloudflared" {
		return result, bad
	}
	result.upstream = stringValues(upstream)
	for _, name := range []string{"release_repository", "rollback_repository", "corpus_repository"} {
		if !matches(m[name], `ghcr\.io/[a-z0-9_./-]+`) {
			return result, bad
		}
	}
	if !matches(m["release_namespace"], `[a-z0-9]+`) || !matches(m["release_bucket"], `[a-z0-9][a-z0-9-]{0,62}`) || !stringSet(m["extensions"], []string{"vector", "ltree"}) {
		return result, bad
	}
	if value, exists := m["frameworks"]; exists {
		block, valid := fields(value, "repository identity namespace bucket min_release_floor", "")
		if !valid || !matches(block["repository"], `ghcr\.io/[a-z0-9_./-]+`) || !matches(block["namespace"], `[a-z0-9]+`) || !matches(block["bucket"], `[a-z0-9][a-z0-9-]{0,62}`) || !positive(block["min_release_floor"]) {
			return result, bad
		}
		identities, valid := keyedIdentities(block["identity"], result.repositories)
		if !valid {
			return result, bad
		}
		result.frameworksIdentity = identities
		result.frameworksRepository = block["repository"].(string)
		for repo, identity := range identities {
			if identity == result.corpusIdentity[repo] {
				return result, bad
			}
		}
	}
	result.releaseRepository = m["release_repository"].(string)
	result.corpusRepository = m["corpus_repository"].(string)
	result.releaseBucket = m["release_bucket"].(string)
	result.releaseNamespace = m["release_namespace"].(string)
	result.region = m["region"].(string)
	result.issuer, ok = m["issuer"].(string)
	workflow, workflowOK := m["workflow_path"].(string)
	if !ok || result.issuer == "" || !workflowOK || workflow == "" {
		return policy{}, bad
	}
	return result, nil
}

func validPolicySurrogates(data []byte) bool {
	inString := false
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return false
		}
		if data[i] != 'u' {
			continue
		}
		if i+4 >= len(data) {
			return false
		}
		value, err := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if value >= 0xdc00 && value <= 0xdfff {
			return false
		}
		if value >= 0xd800 && value <= 0xdbff {
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			low, lowErr := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
			if lowErr != nil || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}

func keyedIdentities(value any, repos []string) (map[string]string, bool) {
	m, ok := value.(map[string]any)
	if !ok || len(m) != len(repos) {
		return nil, false
	}
	out := map[string]string{}
	for _, repo := range repos {
		s, ok := m[repo].(string)
		if !ok || !matches(s, `\^(?:[A-Za-z0-9:/@_-]|\\[.-]|\[0-9\]\+)+\$`) {
			return nil, false
		}
		out[repo] = s
	}
	return out, true
}
func stringSet(value any, expected []string) bool {
	a, ok := value.([]any)
	if !ok || len(a) != len(expected) {
		return false
	}
	got := make([]string, 0, len(a))
	for _, v := range a {
		s, ok := v.(string)
		if !ok {
			return false
		}
		got = append(got, s)
	}
	sort.Strings(got)
	sort.Strings(expected)
	for i := range got {
		if got[i] != expected[i] {
			return false
		}
	}
	return true
}

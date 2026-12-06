package releasechange

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

const (
	PredecessorCapsuleRecipeVersion = "2"
	PredecessorManifestFile         = "manifest.json"
	PredecessorBundleFile           = "manifest.sigstore.json"
	PredecessorFindingsFile         = "findings.json"
	PredecessorIdentityFile         = identityFile

	ManifestSizeLimit = 1 << 20
	BundleSizeLimit   = 2 << 20
	ReportSizeLimit   = 16 << 20
	FindingsSizeLimit = 16 << 20
	IdentitySizeLimit = 1 << 30
)

var (
	vCountryPattern       = regexp.MustCompile(`^[a-z]{2}$`)
	vCurrentOptInRelRegex = regexp.MustCompile(`^[0-9]{8}_[1-9][0-9]*$`)
)

func ValidateCurrentOptInRelease(country, rel string) error {
	if !vCountryPattern.MatchString(country) {
		return refuse("invalid country %q", country)
	}
	if !vCurrentOptInRelRegex.MatchString(rel) || rel[:4] == "0000" {
		return refuse("invalid opted-in release %q", rel)
	}
	if _, err := time.Parse("20060102", rel[:8]); err != nil {
		return refuse("invalid opted-in release date %q: %v", rel, err)
	}
	if len("corpus_"+country+"_"+rel) > 63 {
		return refuse("opted-in release database name exceeds 63 bytes: %s", rel)
	}
	return nil
}

func ValidateHistoricalRelease(rel string) error {
	if _, _, err := releaseOrder(rel); err != nil {
		return refuse("invalid historical release %q: %v", rel, err)
	}
	return nil
}

func CompareVerifiedReleases(left, right string) (int, error) {
	order, err := compareFindingReleases(left, right)
	if err != nil {
		return 0, refuse("compare releases %q and %q: %v", left, right, err)
	}
	return order, nil
}

func PredecessorCapsuleRecipeHash() string {
	return stage.RecipeHash("previous-report", PredecessorCapsuleRecipeVersion)
}

func PredecessorProofInputHash(input, state, artifactSHA256 string) string {
	return stage.RecipeHash("predecessor-proof-input", "1", input, state, artifactSHA256)
}

func NoPreviousProof(country string) (stage.PredecessorProof, error) {
	if !vCountryPattern.MatchString(country) {
		return stage.PredecessorProof{}, refuse("invalid country %q", country)
	}
	return stage.PredecessorProof{
		Version:        1,
		State:          "no_previous",
		Country:        country,
		Rel:            noneValue,
		ReportSHA256:   noneValue,
		ManifestSHA256: noneValue,
		BundleSHA256:   noneValue,
		FindingsSHA256: noneValue,
		IdentitySHA256: noneValue,
		ArtifactSHA256: noneValue,
	}, nil
}

func CapsuleManifestSHA256(memberSHA256 map[string]string) (string, error) {
	if len(memberSHA256) != 3 && len(memberSHA256) != 5 {
		return "", refuse("invalid capsule member count %d", len(memberSHA256))
	}
	required := []string{stage.PreviousReportFile, PredecessorManifestFile, PredecessorBundleFile}
	for _, name := range required {
		if !validBareSHA256(memberSHA256[name]) {
			return "", refuse("missing or invalid capsule member pin %s", name)
		}
	}
	if len(memberSHA256) == 5 {
		for _, name := range []string{PredecessorFindingsFile, PredecessorIdentityFile} {
			if !validBareSHA256(memberSHA256[name]) {
				return "", refuse("missing or invalid capsule evidence pin %s", name)
			}
		}
	}
	lines := make([]string, 0, len(memberSHA256))
	for name, digest := range memberSHA256 {
		switch name {
		case stage.PreviousReportFile, PredecessorManifestFile, PredecessorBundleFile, PredecessorFindingsFile, PredecessorIdentityFile:
		default:
			return "", refuse("unexpected capsule member %q", name)
		}
		if !validBareSHA256(digest) {
			return "", refuse("invalid capsule digest for %s", name)
		}
		lines = append(lines, fmt.Sprintf("%s  %s\n", digest, name))
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "")))
	return hex.EncodeToString(sum[:]), nil
}

func validBareSHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func sha256BytesHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

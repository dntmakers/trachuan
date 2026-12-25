package embedding

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
)

type registryRule string

const (
	ruleFileType        registryRule = "file_type"
	ruleFileName        registryRule = "file_name"
	ruleFileSize        registryRule = "file_size"
	ruleMissingRegistry registryRule = "missing_registry"

	ruleJSON    registryRule = "json"
	ruleNull    registryRule = "null"
	ruleFields  registryRule = "fields"
	ruleType    registryRule = "type"
	ruleInteger registryRule = "integer"

	ruleVersion  registryRule = "version"
	ruleRevision registryRule = "revision"
	ruleDigest   registryRule = "digest"

	ruleReportText      registryRule = "report_text"
	ruleReportComponent registryRule = "report_component"
	ruleReportNumber    registryRule = "report_number"
	ruleReportFixed     registryRule = "report_fixed"
	ruleReportRuntime   registryRule = "report_runtime"
	ruleReportSide      registryRule = "report_side"
	ruleNoReport        registryRule = "no_report"
	ruleAmbiguousReport registryRule = "ambiguous_report"
	ruleUnusedReport    registryRule = "unused_report"

	ruleNoPairs            registryRule = "no_pairs"
	rulePairID             registryRule = "pair_id"
	ruleRepeatedPairID     registryRule = "repeated_pair_id"
	ruleRepeatedDigestPair registryRule = "repeated_digest_pair"
	ruleSharedFields       registryRule = "shared_fields"
	ruleUnknownPair        registryRule = "unknown_pair"

	ruleClassOverlap  registryRule = "class_overlap"
	ruleNoMembers     registryRule = "no_members"
	ruleLanguagePatch registryRule = "language_patch"
	ruleProofSurplus  registryRule = "proof_surplus"
	ruleProofMissing  registryRule = "proof_missing"
)

const maxEchoedBytes = 80

type registryError struct {
	rule   registryRule
	detail string
}

func (e *registryError) Error() string { return string(e.rule) + ": " + e.detail }

func broken(rule registryRule, format string, args ...any) error {
	return &registryError{rule: rule, detail: fmt.Sprintf(format, args...)}
}

func quoted(value string) string {
	escaped := strconv.QuoteToASCII(value[:min(len(value), maxEchoedBytes)])
	if len(value) <= maxEchoedBytes && len(escaped) <= maxEchoedBytes+2 {
		return escaped
	}
	return escaped[:min(len(escaped)-1, maxEchoedBytes+1)] + `"...`
}

func withoutPath(err error) error {
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return pathError.Err
	}
	return err
}

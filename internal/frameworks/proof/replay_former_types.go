//go:build frameworksproof

package proof

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/releaseverify"
)

const (
	FormerVariantRoutingOnly       = "routing_only"
	FormerVariantFusionOnly        = "fusion_only"
	FormerCallerFreeOnly           = "free-only"
	FormerCallerFull               = "full"
	FormerModeOpen                 = "open"
	FormerModeFiltered             = "filtered"
	FormerReasonLookup             = "lookup"
	FormerReasonRouteChanged       = "route_changed"
	FormerReasonProjectionChanged  = "projection_changed"
	FormerReasonNoSharedStatistics = "no_shared_statistics"
	FormerReasonNoCommonRequest    = "no_common_request"
)

var (
	ErrFormerReplayTrace   = errors.New("former replay trace failure")
	ErrFormerDiagnosticRow = errors.New("invalid former diagnostic row")
)

type FormerControlIdentity struct {
	Handle string
	Norm   string
}

type FormerVersionIdentity struct {
	Code         string
	Version      string
	Handle       string
	Access       string
	Released     *string
	Ordinal      int
	Aliases      []string
	CISBenchmark bool
	Controls     []FormerControlIdentity
}

type FormerPoolIdentity struct {
	Release  string
	Versions []FormerVersionIdentity
}

type FormerCase struct {
	ID    string
	Query string
}

type FormerRequestKey struct {
	Release     string              `json:"release"`
	Recipe      int                 `json:"recipe"`
	CaseID      string              `json:"case_id"`
	Caller      string              `json:"caller"`
	Mode        string              `json:"mode"`
	Page        int                 `json:"page"`
	Path        string              `json:"path"`
	Filters     map[string][]string `json:"filters"`
	QuerySHA256 string              `json:"query_sha256"`
}

func (k FormerRequestKey) RequestKeyString() string {
	raw, err := json.Marshal(struct {
		CaseID      string              `json:"case_id"`
		Caller      string              `json:"caller"`
		Mode        string              `json:"mode"`
		Page        int                 `json:"page"`
		Filters     map[string][]string `json:"filters"`
		QuerySHA256 string              `json:"query_sha256"`
	}{k.CaseID, k.Caller, k.Mode, k.Page, k.Filters, k.QuerySHA256})
	if err != nil {
		return ""
	}
	return string(raw)
}

func (k FormerRequestKey) TraceKeyString() string {
	raw, err := json.Marshal(k)
	if err != nil {
		return ""
	}
	return string(raw)
}

type FormerCapturedRequest struct {
	Case    FormerCase
	Caller  string
	Request serve.Request
	Trace   *serve.SearchTrace
}

func (c FormerCapturedRequest) Key(pool FormerPoolIdentity) (FormerRequestKey, error) {
	_, key, err := formerDeriveBinding(c.Case, c.Caller, c.Request, c.Trace, pool)
	return key, err
}

func FormerQuerySHA256(query string) string {
	sum := sha256.Sum256([]byte(query))
	return hex.EncodeToString(sum[:])
}

func CaptureFormerRequest(verifiedCase FormerCase, caller string, request serve.Request, trace *serve.SearchTrace, pool FormerPoolIdentity) (FormerCapturedRequest, error) {
	if _, _, err := formerDeriveBinding(verifiedCase, caller, request, trace, pool); err != nil {
		return FormerCapturedRequest{}, err
	}
	req := request
	req.Filters = formerCloneFilters(request.Filters)
	return FormerCapturedRequest{
		Case:    verifiedCase,
		Caller:  caller,
		Request: req,
		Trace:   trace,
	}, nil
}

func formerCloneFilters(filters map[string][]string) map[string][]string {
	if filters == nil {
		return nil
	}
	out := make(map[string][]string, len(filters))
	for k, vals := range filters {
		out[k] = slices.Clone(vals)
	}
	return out
}

type FormerDiagnosticLeader struct {
	Handle string   `json:"handle"`
	Cosine *float64 `json:"cosine"`
}

type FormerDiagnosticRow struct {
	SourceReleases  []string                `json:"source_releases"`
	Recipe          int                     `json:"recipe"`
	RequestKey      string                  `json:"request_key"`
	Variant         string                  `json:"variant"`
	SourceTraceKeys []string                `json:"source_trace_keys"`
	NotApplicable   bool                    `json:"not_applicable"`
	Reason          *string                 `json:"reason"`
	Order           []string                `json:"order"`
	Leader          *FormerDiagnosticLeader `json:"leader"`
	Route           *string                 `json:"route"`
	Decision        *string                 `json:"decision"`
}

var formerRowKeys = []string{
	"source_releases", "recipe", "request_key", "variant", "source_trace_keys",
	"not_applicable", "reason", "order", "leader", "route", "decision",
}

var formerNonNullKeys = []string{
	"source_releases", "recipe", "request_key", "variant", "source_trace_keys", "not_applicable",
}

func FormerNotApplicableRow(sourceReleases []string, recipe int, requestKey, variant string, sourceTraceKeys []string, reason string) (FormerDiagnosticRow, error) {
	r := reason
	row := FormerDiagnosticRow{
		SourceReleases:  slices.Clone(sourceReleases),
		Recipe:          recipe,
		RequestKey:      requestKey,
		Variant:         variant,
		SourceTraceKeys: slices.Clone(sourceTraceKeys),
		NotApplicable:   true,
		Reason:          &r,
	}
	if err := ValidateFormerDiagnosticRow(row); err != nil {
		return FormerDiagnosticRow{}, err
	}
	return row, nil
}

func ValidateFormerDiagnosticRow(row FormerDiagnosticRow) error {
	if len(row.SourceReleases) == 0 || !formerUniqueReleases(row.SourceReleases) {
		return ErrFormerDiagnosticRow
	}
	if row.Recipe != 2 || row.RequestKey == "" || !formerValidVariant(row.Variant) {
		return ErrFormerDiagnosticRow
	}
	if len(row.SourceTraceKeys) == 0 || !formerUniqueNonEmpty(row.SourceTraceKeys) {
		return ErrFormerDiagnosticRow
	}
	if row.NotApplicable {
		if row.Reason == nil || !formerValidReason(*row.Reason) {
			return ErrFormerDiagnosticRow
		}
		if row.Order != nil || row.Leader != nil || row.Route != nil || row.Decision != nil {
			return ErrFormerDiagnosticRow
		}
		return nil
	}
	if row.Reason != nil || row.Order == nil || row.Route == nil || row.Decision == nil {
		return ErrFormerDiagnosticRow
	}
	if !formerUniqueControlHandles(row.Order) {
		return ErrFormerDiagnosticRow
	}
	route, decision := *row.Route, *row.Decision
	if decision != "answer" && decision != "abstain" {
		return ErrFormerDiagnosticRow
	}
	switch route {
	case "lookup":
		if len(row.Order) == 0 || decision != "answer" || row.Leader == nil || row.Leader.Handle != row.Order[0] || row.Leader.Cosine != nil {
			return ErrFormerDiagnosticRow
		}
	case "pins":
		if row.Variant != FormerVariantRoutingOnly || len(row.Order) == 0 || decision != "answer" || row.Leader == nil || row.Leader.Handle != row.Order[0] || row.Leader.Cosine != nil {
			return ErrFormerDiagnosticRow
		}
	case "ranked":
		if len(row.Order) == 0 {
			if row.Leader != nil || decision != "abstain" {
				return ErrFormerDiagnosticRow
			}
			return nil
		}
		if row.Leader == nil || row.Leader.Handle != row.Order[0] || row.Leader.Cosine == nil || !formerFiniteCosine(*row.Leader.Cosine) {
			return ErrFormerDiagnosticRow
		}
	default:
		return ErrFormerDiagnosticRow
	}
	return nil
}

func EncodeFormerDiagnosticRow(row FormerDiagnosticRow) ([]byte, error) {
	if err := ValidateFormerDiagnosticRow(row); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return nil, ErrFormerDiagnosticRow
	}
	return raw, nil
}

func DecodeFormerDiagnosticRow(raw []byte) (FormerDiagnosticRow, error) {
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(canonical, &fields) != nil || len(fields) != len(formerRowKeys) {
		return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
	}
	for _, key := range formerRowKeys {
		if _, ok := fields[key]; !ok {
			return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
		}
	}
	for _, key := range formerNonNullKeys {
		if bytes.Equal(bytes.TrimSpace(fields[key]), []byte("null")) {
			return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
		}
	}
	if !bytes.Equal(bytes.TrimSpace(fields["leader"]), []byte("null")) {
		var leaderFields map[string]json.RawMessage
		if json.Unmarshal(fields["leader"], &leaderFields) != nil || len(leaderFields) != 2 {
			return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
		}
		if _, ok := leaderFields["handle"]; !ok {
			return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
		}
		if _, ok := leaderFields["cosine"]; !ok {
			return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
		}
		if bytes.Equal(bytes.TrimSpace(leaderFields["handle"]), []byte("null")) {
			return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
		}
	}
	dec := json.NewDecoder(bytes.NewReader(canonical))
	dec.DisallowUnknownFields()
	var row FormerDiagnosticRow
	if dec.Decode(&row) != nil || dec.Decode(new(any)) != io.EOF {
		return FormerDiagnosticRow{}, ErrFormerDiagnosticRow
	}
	if err = ValidateFormerDiagnosticRow(row); err != nil {
		return FormerDiagnosticRow{}, err
	}
	return row, nil
}

func formerValidControlHandle(raw string) bool {
	return strings.Contains(raw, "#") && serve.IsHandle(raw)
}

func formerValidVersionHandle(raw string) bool {
	return !strings.Contains(raw, "#") && serve.IsHandle(raw)
}

func formerControlVersion(raw string) (string, bool) {
	if !formerValidControlHandle(raw) {
		return "", false
	}
	vh, _, _ := strings.Cut(raw, "#")
	return vh, true
}

func formerUniqueControlHandles(items []string) bool {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !formerValidControlHandle(item) || seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func formerValidVariant(v string) bool {
	return v == FormerVariantRoutingOnly || v == FormerVariantFusionOnly
}

func formerValidReason(r string) bool {
	switch r {
	case FormerReasonLookup, FormerReasonRouteChanged, FormerReasonProjectionChanged,
		FormerReasonNoSharedStatistics, FormerReasonNoCommonRequest:
		return true
	default:
		return false
	}
}

func formerUniqueReleases(items []string) bool {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !releaseverify.ValidFrameworksRelease(item) || seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func formerUniqueNonEmpty(items []string) bool {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func formerFinite(v float64) bool       { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func formerFiniteCosine(v float64) bool { return formerFinite(v) && v >= -1 && v <= 1 }

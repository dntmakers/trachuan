//go:build frameworksproof

package proof

import (
	"bytes"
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
	Aliases      []string
	CISBenchmark bool
	Controls     []FormerControlIdentity
}

type FormerPoolIdentity struct {
	Versions []FormerVersionIdentity
}

type FormerRoutingInput struct {
	SourceRelease  string
	RequestKey     string
	SourceTraceKey string
	Query          string
	Trace          *serve.SearchTrace
	Pool           FormerPoolIdentity
}

type FormerFusionInput struct {
	SourceRelease  string
	RequestKey     string
	SourceTraceKey string
	Trace          *serve.SearchTrace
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
	if !formerUniqueNonEmpty(row.Order) {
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

func formerFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func formerFiniteCosine(v float64) bool {
	return formerFinite(v) && v >= -1 && v <= 1
}

func formerVersionHandle(raw string) (string, bool) {
	vh, citation, ok := strings.Cut(raw, "#")
	if !ok || citation == "" {
		return "", false
	}
	parts := strings.Split(vh, ":")
	return vh, len(parts) == 3 && parts[0] == "fw" && parts[1] != "" && parts[2] != ""
}

func formerValidateBaseTrace(release, requestKey, traceKey string, trace *serve.SearchTrace) error {
	if !releaseverify.ValidFrameworksRelease(release) || requestKey == "" || traceKey == "" || trace == nil || trace.Err != nil {
		return ErrFormerReplayTrace
	}
	r := trace.Recipe
	if r.Version != 2 || r.DenseDepth <= 0 || r.LexicalDepth <= 0 || r.K <= 0 ||
		!formerFinite(r.DenseWeight) || r.DenseWeight <= 0 || !formerFinite(r.LexicalWeight) || r.LexicalWeight <= 0 {
		return ErrFormerReplayTrace
	}
	if trace.Request.Path != "retrieval_2" || trace.Order == nil {
		return ErrFormerReplayTrace
	}
	if trace.Request.WholeLookup {
		if trace.Request.Route != "lookup" || len(trace.Order) == 0 {
			return ErrFormerReplayTrace
		}
		for _, entry := range trace.Order {
			if entry.Handle == "" || !entry.Lookup {
				return ErrFormerReplayTrace
			}
		}
		return nil
	}
	if trace.Request.Route != "ranked" || trace.Threshold == nil || !formerFinite(*trace.Threshold) {
		return ErrFormerReplayTrace
	}
	return nil
}

func formerLookupRow(release, requestKey, variant, traceKey string, trace *serve.SearchTrace) (FormerDiagnosticRow, error) {
	order := make([]string, 0, len(trace.Order))
	for _, entry := range trace.Order {
		order = append(order, entry.Handle)
	}
	route, decision := "lookup", "answer"
	row := FormerDiagnosticRow{
		SourceReleases:  []string{release},
		Recipe:          2,
		RequestKey:      requestKey,
		Variant:         variant,
		SourceTraceKeys: []string{traceKey},
		Order:           order,
		Leader:          &FormerDiagnosticLeader{Handle: order[0]},
		Route:           &route,
		Decision:        &decision,
	}
	if err := ValidateFormerDiagnosticRow(row); err != nil {
		return FormerDiagnosticRow{}, ErrFormerReplayTrace
	}
	return row, nil
}

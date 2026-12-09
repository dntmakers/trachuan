package reports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/apps/server/internal/apierror"
)

type Error string

func (e Error) Error() string { return apierror.Message(string(e)) }

const (
	ErrInvalidRequest  Error = "invalid_request"
	ErrRateLimited     Error = "rate_limited"
	ErrReleaseExpired  Error = "release_expired"
	ErrUnavailable     Error = "unavailable"
	ErrUnauthenticated Error = "unauthenticated"
)

type RateLimitError struct{ RetryAfter time.Duration }

func (e RateLimitError) Error() string { return ErrRateLimited.Error() }

func (e RateLimitError) Unwrap() error { return ErrRateLimited }

func RetryDelay(err error) (time.Duration, bool) {
	if !errors.Is(err, ErrRateLimited) {
		return 0, false
	}
	var capErr RateLimitError
	if errors.As(err, &capErr) {
		return capErr.RetryAfter, true
	}
	return time.Hour, true
}

type Input struct {
	Country    string                     `json:"country"`
	Kind       string                     `json:"kind"`
	Handle     string                     `json:"handle,omitempty"`
	Release    string                     `json:"release,omitempty"`
	Suggestion map[string]json.RawMessage `json:"suggestion,omitempty"`
}

func (in *Input) UnmarshalJSON(data []byte) error {
	fields, err := objectMembers(data)
	if err != nil {
		return err
	}
	var next Input
	for name, raw := range fields {
		var dst *string
		switch name {
		case "country":
			dst = &next.Country
		case "kind":
			dst = &next.Kind
		case "handle":
			dst = &next.Handle
		case "release":
			dst = &next.Release
		case "suggestion":
			next.Suggestion, err = objectMembers(raw)
			if err != nil {
				return err
			}
			continue
		default:
			return ErrInvalidRequest
		}
		value, err := stringMember(raw)
		if err != nil {
			return err
		}
		if name == "handle" && value == "" {
			return ErrInvalidRequest
		}
		*dst = value
	}
	*in = next
	return nil
}

func objectMembers(data []byte) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, ErrInvalidRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, ErrInvalidRequest
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, ErrInvalidRequest
		}
		name, ok := token.(string)
		if !ok {
			return nil, ErrInvalidRequest
		}
		if _, duplicate := fields[name]; duplicate {
			return nil, ErrInvalidRequest
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, ErrInvalidRequest
		}
		fields[name] = raw
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, ErrInvalidRequest
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalidRequest
	}
	return fields, nil
}

func stringMember(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	var value string
	if len(raw) == 0 || raw[0] != '"' || !utf8.Valid(raw) || json.Unmarshal(raw, &value) != nil {
		return "", ErrInvalidRequest
	}
	return value, nil
}

type Result struct {
	ReportID     int64  `json:"report_id"`
	State        string `json:"state"`
	Deduplicated bool   `json:"deduplicated"`
}

type Suggestion struct {
	StatusClass    string `json:"status_class,omitempty"`
	EffFrom        string `json:"eff_from,omitempty"`
	EffTo          string `json:"eff_to,omitempty"`
	DocumentNumber string `json:"document_number,omitempty"`
	IssueDate      string `json:"issue_date,omitempty"`
}

type GroupKey struct {
	DocumentKey string
	Anchor      string
	Kind        string
	Target      string
}

type Report struct {
	GroupKey
	Release        string
	DocumentNumber string
	Suggestion     Suggestion
}

type Corpus interface {
	NormalizeNumber(string) string
	Document(context.Context, string) (Document, bool, error)
	AnchorExists(context.Context, string, string) (bool, error)
	HasNumber(context.Context, string) (bool, error)
	HasNumberSegment(context.Context, string) (bool, error)
}

type Document struct{ Number string }

type Lease struct {
	Corpus  Corpus
	Release string
	Done    func()
}

type Resolver interface {
	Resolve(context.Context, string, string) (Lease, error)
}

type LockAccountForReportParams struct{ AccountID int64 }

type AccountState struct{ Exists, Blocked, DeletionRequested bool }

type CountAccountReportsParams struct {
	AccountID int64
	Since     time.Time
}

type AccountCounts struct{ Daily, Open, Retained int64 }

type FindOpenReportParams struct {
	AccountID int64
	GroupKey
}

type InsertReportParams struct {
	AccountID int64
	Report    Report
	CreatedAt time.Time
}

type Store interface {
	LockAccountForReport(context.Context, LockAccountForReportParams) (AccountState, error)
	LockReports(context.Context) error
	CountAccountReports(context.Context, CountAccountReportsParams) (AccountCounts, error)
	OldestAccountReport(context.Context, CountAccountReportsParams) (time.Time, error)
	CountRetainedReports(context.Context) (int64, error)
	FindOpenReport(context.Context, FindOpenReportParams) (Result, bool, error)
	InsertReport(context.Context, InsertReportParams) (Result, error)
}

type Transaction interface {
	Store
	Commit(context.Context) error
	Rollback(context.Context) error
}

type TxRunner interface {
	Begin(context.Context) (Transaction, error)
}

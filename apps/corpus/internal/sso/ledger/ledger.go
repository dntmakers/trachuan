package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Route string
type Purpose string
type Outcome string

const (
	RouteRobots        Route   = "robots"
	RouteTerms         Route   = "terms"
	RouteFAQ           Route   = "faq"
	RouteHome          Route   = "home"
	RouteCatalogue     Route   = "catalogue" //nolint:misspell // The route enum is the agreed wire value.
	RouteHistory       Route   = "history"
	RouteAct           Route   = "act"
	RouteSL            Route   = "sl"
	RouteSupplement    Route   = "supplement"
	RouteFragment      Route   = "fragment"
	PurposePolicy      Purpose = "policy"
	PurposeDiscovery   Purpose = "discovery"
	PurposeExpansion   Purpose = "expansion"
	PurposeBody        Purpose = "body"
	PurposeConditional Purpose = "conditional"
	PurposeControl     Purpose = "control"
	PurposeFallback    Purpose = "fallback"
	OutcomeSuccess     Outcome = "success"
	OutcomeFailure     Outcome = "failure"
	OutcomeRefused     Outcome = "refused"
	OutcomeInterrupted Outcome = "interrupted"
	OutcomeDenied      Outcome = "denied"
)

var ErrConflict = errors.New("ledger conflict")
var ErrBudget = errors.New("ledger budget exhausted")
var ErrFence = errors.New("ledger run fence rejected")

type Reservation struct {
	ID, Scope, Session                string
	RunID                             int64
	Generation                        int32
	Stage, Item                       string
	Route                             Route
	Purpose                           Purpose
	RetryOrdinal                      int32
	StartedAt                         time.Time
	MaxBytes, MaxAttempts, TotalBytes int64
}

type Completion struct {
	Sent                     bool
	Status                   *int32
	Outcome                  Outcome
	Elapsed                  time.Duration
	WireBytes, ExpandedBytes int64
	Paused                   bool
	Overrun                  bool
}

type Summary struct {
	Attempts, ChargedBytes, Incomplete, UncertainBytes int64
	Sends, Pauses                                      int64
	WireBytes, ExpandedBytes                           big.Int
	Overrun                                            bool
}

type Ledger struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Ledger { return &Ledger{pool: pool} }

func validID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			continue
		}
		if c != '-' || i == 0 || i == len(s)-1 || s[i-1] == '-' {
			return false
		}
	}
	return true
}

func validItem(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validRoute(route Route) bool {
	switch route {
	case RouteRobots, RouteTerms, RouteFAQ, RouteHome, RouteCatalogue, RouteHistory, RouteAct, RouteSL, RouteSupplement, RouteFragment:
		return true
	default:
		return false
	}
}

func validPurpose(purpose Purpose) bool {
	switch purpose {
	case PurposePolicy, PurposeDiscovery, PurposeExpansion, PurposeBody, PurposeConditional, PurposeControl, PurposeFallback:
		return true
	default:
		return false
	}
}

func validScope(scope string) bool {
	parts := strings.SplitN(scope, ":", 2)
	if len(parts) != 2 {
		return false
	}
	switch parts[0] {
	case "run":
		id, err := strconv.ParseInt(parts[1], 10, 64)
		return err == nil && id > 0 && strconv.FormatInt(id, 10) == parts[1]
	case "fixture", "trial":
		return validID(parts[1])
	default:
		return false
	}
}

func validateReservation(r Reservation) error {
	if !validID(r.ID) || !validID(r.Session) || !validScope(r.Scope) || !validRoute(r.Route) || !validPurpose(r.Purpose) || r.RetryOrdinal < 0 || r.RetryOrdinal > 1 || r.MaxBytes <= 0 || r.MaxAttempts <= 0 || r.TotalBytes <= 0 || r.MaxBytes > r.TotalBytes || r.StartedAt.IsZero() || r.StartedAt.Nanosecond()%1000 != 0 {
		return fmt.Errorf("invalid reservation")
	}
	parts := strings.SplitN(r.Scope, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid scope")
	}
	switch parts[0] {
	case "run":
		if r.RunID <= 0 || parts[1] != strconv.FormatInt(r.RunID, 10) || r.Generation < 0 || !validItem(r.Item) || (r.Stage != "discover" && r.Stage != "expand" && r.Stage != "fetch") {
			return fmt.Errorf("invalid run coordinates")
		}
	case "fixture", "trial":
		if !validID(parts[1]) || r.RunID != 0 || r.Generation != 0 || r.Stage != "" || r.Item != "" {
			return fmt.Errorf("invalid probe coordinates")
		}
	default:
		return fmt.Errorf("invalid scope")
	}
	return nil
}

func (l *Ledger) Reserve(ctx context.Context, r Reservation) (bool, error) {
	if err := validateReservation(r); err != nil {
		return false, err
	}
	created := false
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if r.RunID != 0 {
			var ok bool
			err := tx.QueryRow(ctx, `SELECT true FROM run WHERE id=$1 AND country='sg' AND generation=$2 AND state='running' FOR SHARE`, r.RunID, r.Generation).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrFence
			}
			if err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO sso_budget(scope,max_attempts,max_bytes) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, r.Scope, r.MaxAttempts, r.TotalBytes)
		if err != nil {
			return err
		}
		var attempts, charged, maxAttempts, maxBytes int64
		var overrun bool
		if err = tx.QueryRow(ctx, `SELECT attempts,charged_bytes,max_attempts,max_bytes,overrun FROM sso_budget WHERE scope=$1 FOR UPDATE`, r.Scope).Scan(&attempts, &charged, &maxAttempts, &maxBytes, &overrun); err != nil {
			return err
		}
		if maxAttempts != r.MaxAttempts || maxBytes != r.TotalBytes {
			return ErrConflict
		}
		var runID, generation, stage, item any
		if r.RunID != 0 {
			runID, generation, stage, item = r.RunID, r.Generation, r.Stage, r.Item
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT scope=$2 AND run_id IS NOT DISTINCT FROM $3 AND generation IS NOT DISTINCT FROM $4 AND stage IS NOT DISTINCT FROM $5 AND item_key IS NOT DISTINCT FROM $6 AND session_id=$7 AND route=$8 AND purpose=$9 AND retry_ordinal=$10 AND started_at<=$11 AND max_bytes=$12 FROM sso_attempt WHERE id=$1`, r.ID, r.Scope, runID, generation, stage, item, r.Session, r.Route, r.Purpose, r.RetryOrdinal, r.StartedAt, r.MaxBytes).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return ErrConflict
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if overrun || attempts >= maxAttempts || r.MaxBytes > maxBytes-charged {
			return ErrBudget
		}
		_, err = tx.Exec(ctx, `INSERT INTO sso_attempt(id,scope,run_id,generation,stage,item_key,session_id,route,purpose,retry_ordinal,started_at,max_bytes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, r.ID, r.Scope, runID, generation, stage, item, r.Session, r.Route, r.Purpose, r.RetryOrdinal, r.StartedAt, r.MaxBytes)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sso_budget SET attempts=attempts+1, charged_bytes=charged_bytes+$2 WHERE scope=$1`, r.Scope, r.MaxBytes)
		if err == nil {
			created = true
		}
		return err
	})
	if err != nil {
		return false, fmt.Errorf("reserve attempt: %w", err)
	}
	return created, nil
}

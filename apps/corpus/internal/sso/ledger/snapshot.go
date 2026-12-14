package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type SnapshotRow struct {
	Reservation Reservation
	Completion  *Completion
}

type FixtureSnapshot struct {
	Exists                                        bool
	ReadComplete                                  bool
	Scope                                         string
	Database                                      string
	Attempts, ChargedBytes, MaxAttempts, MaxBytes int64
	Sends, Pauses                                 int64
	WireBytes, ExpandedBytes                      big.Int
	Blocked                                       bool
	Rows                                          []SnapshotRow
}

func (l *Ledger) FixtureSnapshot(ctx context.Context, id string) (FixtureSnapshot, error) {
	var result FixtureSnapshot
	if !validID(id) || len(id) > 32 || strings.Contains(id, "--") {
		return result, errors.New("invalid fixture id")
	}
	result.Scope = "fixture:" + id
	err := pgx.BeginTxFunc(ctx, l.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var name, user, address string
		var port int
		if err := tx.QueryRow(ctx, `SELECT current_database(),current_user,COALESCE(inet_server_addr()::text,''),COALESCE(inet_server_port(),0)`).Scan(&name, &user, &address, &port); err != nil {
			return err
		}
		cfg := l.pool.Config().ConnConfig
		identity, err := json.Marshal(struct {
			Host                    string
			Port                    uint16
			Database, User, Address string
			ServerPort              int
		}{cfg.Host, cfg.Port, name, user, address, port})
		if err != nil {
			return err
		}
		sum := sha256.Sum256(identity)
		result.Database = hex.EncodeToString(sum[:])
		var wireTotal, expandedTotal string
		err = tx.QueryRow(ctx, `SELECT attempts,charged_bytes,max_attempts,max_bytes,overrun,sends,pauses,wire_bytes::text,expanded_bytes::text FROM sso_budget WHERE scope=$1`, result.Scope).Scan(&result.Attempts, &result.ChargedBytes, &result.MaxAttempts, &result.MaxBytes, &result.Blocked, &result.Sends, &result.Pauses, &wireTotal, &expandedTotal)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, ok := result.WireBytes.SetString(wireTotal, 10); !ok {
			return errors.New("invalid wire total")
		}
		if _, ok := result.ExpandedBytes.SetString(expandedTotal, 10); !ok {
			return errors.New("invalid expanded total")
		}
		result.Exists = true
		rows, err := tx.Query(ctx, `SELECT id,session_id,route,purpose,retry_ordinal,started_at,max_bytes,sent,status,outcome,elapsed_ns,wire_bytes,expanded_bytes,paused,overrun FROM sso_attempt WHERE scope=$1 ORDER BY id`, result.Scope)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row SnapshotRow
			var sent, paused *bool
			var status *int32
			var outcome *string
			var elapsed, wire, expanded *int64
			var overrun bool
			row.Reservation.Scope = result.Scope
			row.Reservation.MaxAttempts = result.MaxAttempts
			row.Reservation.TotalBytes = result.MaxBytes
			if err := rows.Scan(&row.Reservation.ID, &row.Reservation.Session, &row.Reservation.Route, &row.Reservation.Purpose, &row.Reservation.RetryOrdinal, &row.Reservation.StartedAt, &row.Reservation.MaxBytes, &sent, &status, &outcome, &elapsed, &wire, &expanded, &paused, &overrun); err != nil {
				return err
			}
			if outcome != nil {
				if sent == nil || elapsed == nil || wire == nil || expanded == nil || paused == nil {
					return errors.New("incomplete ledger completion")
				}
				row.Completion = &Completion{Sent: *sent, Status: status, Outcome: Outcome(*outcome), Elapsed: time.Duration(*elapsed), WireBytes: *wire, ExpandedBytes: *expanded, Paused: *paused, Overrun: overrun}
			} else if sent != nil || status != nil || elapsed != nil || wire != nil || expanded != nil || paused != nil || overrun {
				return errors.New("invalid open reservation")
			}
			result.Rows = append(result.Rows, row)
		}
		return rows.Err()
	})
	if err != nil {
		return FixtureSnapshot{}, fmt.Errorf("snapshot fixture ledger: %w", err)
	}
	result.ReadComplete = true
	return result, nil
}

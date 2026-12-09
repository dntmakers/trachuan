package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/classify"
)

func runSubmissions(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	opts, err := options(args, map[string]bool{"--rebuild": false, "--reconcile": true, "--abandon": true})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	actions := 0
	for _, key := range []string{"--rebuild", "--reconcile", "--abandon"} {
		if opts[key] != "" {
			actions++
		}
	}
	if actions > 1 {
		_, _ = fmt.Fprintln(stderr, "choose one of --rebuild, --reconcile ID or --abandon ID")
		return 2
	}
	runner, _, _, closeRunner, err := openSubmissionRunner(ctx, runnerMode(actions == 0), opts["--reconcile"] != "" || opts["--abandon"] != "")
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeSubmissionRunner(closeRunner, stderr, &code)
	switch {
	case opts["--rebuild"] != "":
		err = runner.Rebuild(ctx)
	case opts["--reconcile"] != "":
		err = runner.Reconcile(ctx, opts["--reconcile"], false)
	case opts["--abandon"] != "":
		err = runner.Reconcile(ctx, opts["--abandon"], true)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	unlock, err := runner.Repository.Lock(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer unlock()
	rows, err := runner.Repository.List(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	for _, view := range runner.SubmissionViews(rows) {
		if err = printSubmissionView(stdout, view); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	return 0
}

func printSubmissionView(out io.Writer, view classify.SubmissionView) error {
	s := view.Submission
	requests := 0
	for _, item := range s.Items {
		if !item.Local {
			requests++
		}
	}
	marker := ""
	if view.WorkshopLag {
		marker = " workshop_lags_settlement=true"
	} else if view.SettlementUnreadable {
		marker = " settlement_unreadable=true"
	}
	_, err := fmt.Fprintf(out, "id=%s release=%s/%s state=%s requests=%d created_at=%s window_end=%s reserved_micro_usd=%d reservation_is_estimate=%t cost_micro_usd=%d settled=%t%s\n", s.ID, s.Country, s.Release, s.State, requests, s.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"), s.CreatedAt.Add(10*time.Minute).UTC().Format("2006-01-02T15:04:05Z"), s.ReserveMicroUSD, !s.Settled, s.CostMicroUSD, s.Settled, marker)
	if err != nil {
		return fmt.Errorf("write submission summary: %w", err)
	}
	return nil
}

func runSubmissionCancel(ctx context.Context, args []string, stderr io.Writer) (code int) {
	opts, err := options(args, map[string]bool{"--submission": true, "--out": true})
	if err != nil || opts["--submission"] == "" || opts["--out"] == "" {
		_, _ = fmt.Fprintln(stderr, "usage: corpus cancel --submission ID --out DIR")
		return 2
	}
	runner, _, _, closeRunner, err := openSubmissionRunner(ctx, batchapi.InvocationWrite, true)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeSubmissionRunner(closeRunner, stderr, &code)
	if err = runner.Cancel(ctx, opts["--submission"], opts["--out"]); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func closeSubmissionRunner(closeRunner func() error, stderr io.Writer, code *int) {
	if err := closeRunner(); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		if *code == 0 {
			*code = 1
		}
	}
}

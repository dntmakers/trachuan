package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/config"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	fwbuild "danny.vn/trachuan/internal/frameworks/build"
	"github.com/jackc/pgx/v5/pgxpool"
)

func parseCheckOptions(args []string, review bool) (ocrcheck.Options, error) {
	allowed := map[string]bool{"--model": true, "--effort": true, "--check-version": true}
	if !review {
		for k, v := range map[string]bool{"--entries": true, "--in-flight": true, "--limit-docs": true, "--max-usd": true, "--batch": false, "--dry-run": false, "--reconcile": false, "--retry-failed": false, "--abandon": true} {
			allowed[k] = v
		}
	}
	flags, err := options(args, allowed)
	if err != nil {
		return ocrcheck.Options{}, err
	}
	o := ocrcheck.Options{Abandon: flags["--abandon"], Model: "claude-sonnet-5-5", Effort: "medium", Batch: flags["--batch"] != "", DryRun: flags["--dry-run"] != "", Reconcile: flags["--reconcile"] != "", RetryFailed: flags["--retry-failed"] != ""}
	if value, ok := flags["--check-version"]; ok {
		o.CheckVersion, err = strconv.Atoi(value)
		if err != nil || o.CheckVersion == 0 {
			return o, fmt.Errorf("--check-version must be 2, 3 or 4")
		}
	}
	if err = o.ValidateVersion(); err != nil {
		return o, err
	}
	if flags["--model"] != "" {
		o.Model = flags["--model"]
	}
	if flags["--effort"] != "" {
		o.Effort = flags["--effort"]
	}
	if o.Model != "claude-sonnet-5-5" && o.Model != "claude-opus-5-5" {
		return o, fmt.Errorf("--model must be claude-sonnet-5-5 or claude-opus-5-5")
	}
	switch o.Effort {
	case "low", "medium", "high", "xhigh", "max":
	default:
		return o, fmt.Errorf("unsupported --effort")
	}
	if review {
		return o, nil
	}
	o.MaxUSD, err = strconv.ParseFloat(flags["--max-usd"], 64)
	if err != nil || o.MaxUSD <= 0 || math.IsNaN(o.MaxUSD) || math.IsInf(o.MaxUSD, 0) || o.MaxUSD > 1e9 {
		return o, fmt.Errorf("a positive finite --max-usd is required")
	}
	if value, ok := flags["--entries"]; ok {
		seen := map[int64]bool{}
		for _, part := range strings.Split(value, ",") {
			id, parseErr := strconv.ParseInt(part, 10, 64)
			if parseErr != nil || id < 1 || seen[id] {
				return o, fmt.Errorf("--entries requires distinct positive comma-separated OCR text ids")
			}
			seen[id] = true
			o.Entries = append(o.Entries, id)
		}
	}
	if value, ok := flags["--limit-docs"]; ok {
		o.LimitDocs, err = strconv.Atoi(value)
		if err != nil || o.LimitDocs < 0 {
			return o, fmt.Errorf("--limit-docs must be nonnegative")
		}
	}
	if value, ok := flags["--in-flight"]; ok {
		o.InFlight, err = strconv.Atoi(value)
		if err != nil || o.InFlight < 1 || o.InFlight > 8 || o.CheckVersion < 3 {
			return o, fmt.Errorf("--in-flight requires check version 3 or 4 and a value from 1 to 8")
		}
	}
	if o.Reconcile && o.DryRun {
		return o, fmt.Errorf("--reconcile and --dry-run cannot be combined")
	}
	if err = o.Validate(); err != nil {
		return o, err
	}
	return o, nil
}

type checkGuard interface {
	ocrcheck.ProviderGuard
	ocrcheck.ContractWriter
}

type checkDependencies struct {
	renderer ocrcheck.Renderer
	jpeg     ocrcheck.JPEGRenderer
	config   func() (fwbuild.Config, error)
}

func (deps checkDependencies) renderers(o ocrcheck.Options) (ocrcheck.Renderer, ocrcheck.JPEGRenderer, error) {
	renderer, jpegRenderer := deps.renderer, deps.jpeg
	if o.Reconcile || o.Abandon != "" || renderer != nil && jpegRenderer != nil {
		return renderer, jpegRenderer, nil
	}
	poppler, err := edgePoppler(deps.config)
	if err != nil {
		return nil, nil, err
	}
	if renderer == nil {
		renderer = poppler
	}
	if jpegRenderer == nil {
		jpegRenderer = poppler
	}
	return renderer, jpegRenderer, nil
}

func runOCRCheck(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return checkDependencies{}.run(ctx, args, stdout, stderr)
}

func (deps checkDependencies) run(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	if len(args) < 2 {
		_, _ = fmt.Fprintln(stderr, "usage: corpus ocr check <cc> <rel> --max-usd USD [--model MODEL] [--effort EFFORT] [--check-version 2|3|4] [--limit-docs N] [--entries ID[,ID...]] [--in-flight N] [--batch] [--dry-run] [--reconcile] [--retry-failed] [--abandon SUBMISSION_ID] | --scan")
		return 2
	}
	if slices.Contains(args[2:], "--scan") {
		return runCheckScan(ctx, args, stdout, stderr)
	}
	o, err := parseCheckOptions(args[2:], false)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	root := os.Getenv("CORPUS_OCR_STORE")
	if root == "" {
		_, _ = fmt.Fprintln(stderr, "CORPUS_OCR_STORE is required")
		return 1
	}
	if !o.DryRun {
		unlock, lockErr := lockOCRStore(root)
		if lockErr != nil {
			_, _ = fmt.Fprintln(stderr, lockErr)
			return 1
		}
		defer unlock()
	}
	env, inv, err := openCheckInvocation(ctx, args[0], args[1], runnerMode(o.DryRun))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeSubmissionRunner(func() error { return closeCheckInvocation(ctx, inv, env.db) }, stderr, &code)
	var guard checkGuard = inv
	if inv.Version2() {
		if o.DryRun {
			unlockStore, lockErr := ocrcheck.LockStore(root, false)
			if lockErr != nil {
				_, _ = fmt.Fprintln(stderr, lockErr)
				return 1
			}
			defer unlockStore()
		} else {
			workshop, lockErr := ocrcheck.NewGuardedDatabase(env.db, env.root, inv).LockWorkshop(ctx)
			if lockErr != nil {
				_, _ = fmt.Fprintln(stderr, lockErr)
				return 1
			}
			defer closeSubmissionRunner(func() error { return workshop.Close(ctx) }, stderr, &code)
			guard = ocrcheck.WorkshopGuard{Invocation: inv, Workshop: workshop}
		}
	}
	renderer, jpegRenderer, rendererErr := deps.renderers(o)
	if rendererErr != nil {
		_, _ = fmt.Fprintln(stderr, rendererErr)
		return 1
	}
	runner := ocrcheck.Runner{Contract: inv, Renderer: renderer, JPEGRenderer: jpegRenderer, Repository: ocrcheck.NewGuardedDatabase(env.db, env.root, guard), LoadDocuments: func(ctx context.Context) ([]ocrcheck.Document, error) {
		return env.checkDocuments(ctx, o.CheckerID(), o.CheckVersion >= 3)
	}}
	if o.Abandon == "" {
		newClient := func() (ocrcheck.Client, error) {
			client, clientErr := ocrcheck.NewSDKClient(guard)
			if clientErr != nil {
				return nil, clientErr
			}
			return client, nil
		}
		if inv.Version2() {
			runner.NewClient = newClient
		} else if runner.Client, err = newClient(); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	summary, err := runner.Run(ctx, nil, o)
	_, _ = fmt.Fprintf(stdout, "checker: %s\ncomplete: %d\nfailed: %d\nskipped_retry_limit: %d\nsubmitted: %d\npending: %d\nattached: %d\nabandoned: %d\nspend USD: %.6f\nestimated documents: %d\nworst-case estimate USD: %.6f\n", o.CheckerID(), summary.Complete, summary.Failed, summary.SkippedRetryLimit, summary.Submitted, summary.Pending, summary.Attached, summary.Abandoned, float64(summary.CostMicroUSD)/1e6, summary.Estimated, float64(summary.EstimateMicroUSD)/1e6)
	printCheckDocuments(stdout, summary.Documents)
	for _, notice := range summary.Notices {
		_, _ = fmt.Fprintln(stderr, notice)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		if errors.Is(err, ocrcheck.ErrBudget) {
			return 2
		}
		return 1
	}
	return 0
}

func openCheckInvocation(ctx context.Context, cc, rel string, mode batchapi.InvocationMode) (*checkRun, *batchapi.Invocation, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return nil, nil, err
	}
	roots, err := batchapi.ResolveStoreRoots(cfg, os.Getenv)
	if err != nil {
		return nil, nil, err
	}
	env, err := openCheckRun(ctx, cc, rel)
	if err != nil {
		return nil, nil, err
	}
	inv, err := batchapi.OpenInvocation(ctx, env.db, roots, mode)
	if err != nil {
		env.db.Close()
		return nil, nil, err
	}
	return env, inv, nil
}

type invocationCloser interface {
	Close(context.Context) error
}

func closeCheckInvocation(ctx context.Context, inv invocationCloser, db *pgxpool.Pool) error {
	err := inv.Close(ctx)
	db.Close()
	return err
}

func printCheckDocuments(out io.Writer, documents []ocrcheck.DocumentSummary) {
	for _, doc := range documents {
		_, _ = fmt.Fprintf(out, "ocr_text_id=%d pages=%d input_tokens=%d output_tokens=%d cost_usd=%.6f outcome=%s\n", doc.EntryID, doc.Pages, doc.InputTokens, doc.OutputTokens, float64(doc.CostMicroUSD)/1e6, doc.Outcome)
	}
}

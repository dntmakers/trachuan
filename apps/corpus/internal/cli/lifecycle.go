package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/classify"
	"danny.vn/trachuan/apps/corpus/internal/config"
	"danny.vn/trachuan/apps/corpus/internal/run"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/worker"
	"danny.vn/trachuan/apps/corpus/internal/workflow"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/client"
)

func dependencies(ctx context.Context, needSources bool, cc string) (run.Deps, func(), error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return run.Deps{}, nil, fmt.Errorf("load configuration: %w", err)
	}
	if needSources && cfg.CheckpointDir == "" {
		return run.Deps{}, nil, fmt.Errorf("CORPUS_CHECKPOINT_DIR is required")
	}
	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return run.Deps{}, nil, fmt.Errorf("open workshop: %w", err)
	}
	temporalClient, err := client.Dial(client.Options{HostPort: cfg.TemporalAddress, Namespace: cfg.Namespace})
	if err != nil {
		db.Close()
		return run.Deps{}, nil, fmt.Errorf("connect Temporal: %w", err)
	}
	closeDeps := func() { temporalClient.Close(); db.Close() }
	index := workflow.Deps{}
	if needSources {
		index, err = worker.IndexDeps(ctx, cfg)
		if err != nil {
			closeDeps()
			return run.Deps{}, nil, err
		}
	}
	registry := workflow.Default(index)
	stages := registry.Names()
	d := run.Deps{Artifacts: artifact.Store{Root: cfg.Artifacts}, BatchesInFlight: cfg.BatchesInFlight, FetchBatchesInFlight: cfg.FetchBatchesInFlight, HeartbeatTimeout: cfg.HeartbeatTimeout, DB: db, Temporal: temporalClient, Stages: stages, RecipesFor: func(snapshot stage.Snapshot) map[string]string {
		return registry.Recipes(snapshot)
	}, TaxonomyVersion: index.Build.Taxonomy.Version()}
	if needSources {
		if !regexp.MustCompile(`^[a-z]{2}$`).MatchString(cc) {
			closeDeps()
			return run.Deps{}, nil, fmt.Errorf("invalid country %q", cc)
		}
		data, readErr := os.ReadFile("sources/" + cc + ".yaml")
		if readErr != nil {
			closeDeps()
			return run.Deps{}, nil, fmt.Errorf("read source list: %w", readErr)
		}
		d.SourceList, err = sourceSnapshot(data)
		if err != nil {
			closeDeps()
			return run.Deps{}, nil, fmt.Errorf("freeze sources: %w", err)
		}
	}
	return d, closeDeps, nil
}

func options(args []string, allowed map[string]bool) (map[string]string, error) {
	values := make(map[string]string)
	for i := 0; i < len(args); i++ {
		name := args[i]
		hasValue, ok := allowed[name]
		if !ok {
			return nil, fmt.Errorf("unknown option %q", name)
		}
		if _, exists := values[name]; exists {
			return nil, fmt.Errorf("duplicate option %q", name)
		}
		if hasValue {
			i++
			if i == len(args) {
				return nil, fmt.Errorf("missing value for %s", name)
			}
			values[name] = args[i]
		} else {
			values[name] = "true"
		}
	}
	return values, nil
}

func lifecycle(ctx context.Context, name string, args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		_, _ = fmt.Fprintf(stderr, "usage: corpus %s <cc> <rel> [options]\n", name)
		return 2
	}
	cc, rel := args[0], args[1]
	allowed := map[string]bool{}
	switch name {
	case "start":
		allowed["--until"] = true
		allowed["--previous-manifest"] = true
		allowed["--previous-report"] = true
		allowed["--previous-release-dir"] = true
		allowed["--classification-set"] = true
		allowed["--no-classification-set"] = false
		allowed["--no-previous-report"] = false
	case "recover":
		allowed["--terminate"] = false
	case "accept-gaps":
		allowed["--kind"] = true
		allowed["--note"] = true
	}
	opts, err := options(args[2:], allowed)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if name == "accept-gaps" && opts["--kind"] == "" {
		_, _ = fmt.Fprintln(stderr, "--kind is required")
		return 2
	}
	var choice run.ReportChoice
	if name == "start" {
		if selection, present := opts["--classification-set"]; present && !classify.ValidClassificationSetDigest(selection) {
			_, _ = fmt.Fprintln(stderr, "--classification-set needs a SHA-256 digest")
			return 2
		}
		choice, err = reportChoice(opts)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
	}
	d, closeDeps, err := dependencies(ctx, name == "start", cc)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeDeps()
	var result any
	switch name {
	case "start":
		d.ClassificationSetSHA256 = opts["--classification-set"]
		d.NoClassificationSet = opts["--no-classification-set"] == "true"
		applyStartFlags(&d, choice, stdout)
		err = run.Start(ctx, d, cc, rel, opts["--until"], opts["--previous-manifest"])
	case "status":
		report, statusErr := run.Status(ctx, d, cc, rel)
		err = statusErr
		if err == nil {
			var sources []store.RunSource
			sources, err = store.New(d.DB).ListRunSources(ctx, report.Run.ID)
			if err == nil {
				paused := pausedSources(sources)
				result = struct {
					run.Report
					PausedSources []store.RunSource `json:"paused_sources"`
				}{report, paused}
			}
		}
	case "cancel":
		err = run.Cancel(ctx, d, cc, rel)
	case "recover":
		err = run.Recover(ctx, d, cc, rel, opts["--terminate"] == "true")
	case "gaps":
		result, err = run.ListGaps(ctx, d, cc, rel)
	case "accept-gaps":
		result, err = run.AcceptGaps(ctx, d, cc, rel, opts["--kind"], opts["--note"])
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if result != nil {
		if encodeErr := json.NewEncoder(stdout).Encode(result); encodeErr != nil {
			_, _ = fmt.Fprintln(stderr, encodeErr)
			return 1
		}
	}
	return 0
}

func applyStartFlags(d *run.Deps, choice run.ReportChoice, stdout io.Writer) {
	d.PreviousReport = choice
	d.Notice = func(message string) { _, _ = fmt.Fprintln(stdout, message) }
}

func reportChoice(opts map[string]string) (run.ReportChoice, error) {
	path, hasPath := opts["--previous-report"]
	releaseDir, hasDir := opts["--previous-release-dir"]
	_, none := opts["--no-previous-report"]
	if hasPath && none {
		return run.ReportChoice{}, fmt.Errorf("use only one of --previous-report and --no-previous-report")
	}
	if hasDir && none {
		return run.ReportChoice{}, fmt.Errorf("use only one of --previous-report/--previous-release-dir and --no-previous-report")
	}
	if hasPath && path == "" {
		return run.ReportChoice{}, fmt.Errorf("--previous-report needs a file")
	}
	if hasDir && releaseDir == "" {
		return run.ReportChoice{}, fmt.Errorf("--previous-release-dir needs a directory")
	}
	if hasDir && !hasPath {
		return run.ReportChoice{}, fmt.Errorf("--previous-release-dir requires --previous-report")
	}
	return run.ReportChoice{Path: path, ReleaseDir: releaseDir, None: none}, nil
}

func pausedSources(sources []store.RunSource) []store.RunSource {
	paused := make([]store.RunSource, 0)
	for _, source := range sources {
		if source.State == "source_paused" {
			paused = append(paused, source)
		}
	}
	return paused
}

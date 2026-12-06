package relate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/discover"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/stage/relate/textrule"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type Stage struct{ distinctTargets bool }

func New() *Stage { return &Stage{} }

func NewV6() *Stage { return &Stage{distinctTargets: true} }

func (*Stage) Name() string { return "relate" }

func (s *Stage) Recipe(snapshot stage.Snapshot) string {
	if s.distinctTargets {
		return s.RecipeV6(snapshot)
	}
	list, _ := source.Parse(snapshot.SourceList)
	return stage.RecipeHash("relate", "vbpl-relations/1", "chinhphu-empty/1", list.RelationCodesHash(), "text_rules:"+textrule.RulesVersion, list.CentralIssuersHash())
}

func PairInputHash(fetch, extract string) string {
	if extract == "" {
		extract = "-"
	}
	sum := sha256.Sum256([]byte("fetch:" + fetch + "\nextract:" + extract))
	return hex.EncodeToString(sum[:])
}

func extractHash(row store.GetRunItemCommittedRow) (string, bool) {
	switch row.State {
	case "done":
		if row.ArtifactSha256 != nil {
			return *row.ArtifactSha256, true
		}
	case "gap", "failed":
		if row.ArtifactSha256 == nil {
			return "-", true
		}
	}
	return "", false
}

func getExtractHash(ctx context.Context, q *store.Queries, runID int64, key string) (string, bool, error) {
	row, err := q.GetRunItemCommitted(ctx, store.GetRunItemCommittedParams{RunID: runID, Stage: "extract", ItemKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("load extract item: %w", err)
	}
	hash, finished := extractHash(row)
	return hash, finished, nil
}

func (*Stage) Plan(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, error) {
	q := store.New(env.DB)
	active, err := membership.FinalActiveKeys(ctx, q, run)
	if err != nil {
		return nil, err
	}
	inputs, err := q.ListExtractInputs(ctx, run.ID)
	if err != nil {
		return nil, fmt.Errorf("list fetch artifacts: %w", err)
	}
	items := make([]stage.Item, 0, len(inputs))
	for _, input := range inputs {
		if active != nil && !active[input.ItemKey] {
			continue
		}
		extract, finished, getErr := getExtractHash(ctx, q, run.ID, input.ItemKey)
		if getErr != nil {
			return nil, getErr
		}
		if finished {
			items = append(items, stage.Item{Key: input.ItemKey, InputHash: PairInputHash(input.Sha256, extract)})
		}
	}
	return items, nil
}

func (s *Stage) Process(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	q := store.New(env.DB)
	input, err := q.GetExtractInput(ctx, store.GetExtractInputParams{RunID: run.ID, ItemKey: item.Key})
	if err != nil {
		return stage.Output{}, fmt.Errorf("load fetch artifact: %w", err)
	}
	extract, finished, err := getExtractHash(ctx, q, run.ID, item.Key)
	if err != nil {
		return stage.Output{}, err
	}
	if !finished || PairInputHash(input.Sha256, extract) != item.InputHash {
		return stage.Output{}, stage.Retryable(fmt.Errorf("relate input hash changed for %q", item.Key))
	}
	if verifyErr := verifyFetch(env.Artifacts.Abs(input.Path), input.Sha256); verifyErr != nil {
		return stage.Output{}, verifyErr
	}
	rows := []relation{}
	report := relationReport{Unmapped: []string{}}
	secondary := strings.HasPrefix(item.Key, "vn:chinhphu:")
	if !secondary {
		report.Text = newTextReport()
		detail, readErr := os.ReadFile(filepath.Join(env.Artifacts.Abs(input.Path), "detail.json"))
		if readErr != nil {
			return stage.Output{}, fmt.Errorf("read detail: %w", readErr)
		}
		diagram, readErr := os.ReadFile(filepath.Join(env.Artifacts.Abs(input.Path), "diagram.json"))
		if readErr != nil {
			return stage.Output{}, fmt.Errorf("read diagram: %w", readErr)
		}
		list, parseErr := source.Parse(run.Snapshot.SourceList)
		if parseErr != nil {
			return stage.Output{}, fmt.Errorf("parse source list: %w", parseErr)
		}
		rows, report.Unmapped, err = relations(detail, diagram, list.RelationCodes)
		if err != nil {
			return stage.Output{}, fmt.Errorf("extract relations: %w", err)
		}
		document, readErr := fetch.ReadDocument(env.Artifacts.Abs(input.Path), item.Key)
		if readErr != nil {
			return stage.Output{}, fmt.Errorf("read relation document: %w", readErr)
		}
		if extract != "-" && !document.IsConsolidated {
			rows, report.Text, err = s.processText(ctx, env, run, item, extract, rows, list.CentralIssuers)
			if err != nil {
				return stage.Output{}, err
			}
		}
	}

	art, err := env.Artifacts.Publish(ctx, s.Name(), item.InputHash, s.Recipe(run.Snapshot), func(dir string) error {
		for _, file := range []struct {
			name  string
			value any
		}{{"relations.json", rows}, {"report.json", report}} {
			b, marshalErr := json.Marshal(file.value)
			if marshalErr != nil {
				return fmt.Errorf("encode %s: %w", file.name, marshalErr)
			}
			if writeErr := os.WriteFile(filepath.Join(dir, file.name), b, 0600); writeErr != nil {
				return fmt.Errorf("write %s: %w", file.name, writeErr)
			}
		}
		if secondary {
			evidence := []byte(`{"source":"chinhphu","relations":"not_parsed"}`)
			if writeErr := os.WriteFile(filepath.Join(dir, "evidence.json"), evidence, 0600); writeErr != nil {
				return fmt.Errorf("write evidence: %w", writeErr)
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return stage.Output{}, fmt.Errorf("publish relate artifact: %w", err)
	}
	return stage.Output{Artifact: &art, State: "done"}, nil
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err = json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func (*Stage) Rows(_ context.Context, env stage.Env, art artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	var rows []relation
	if err := readJSON(filepath.Join(env.Artifacts.Abs(art.Path), "relations.json"), &rows); err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx pgx.Tx, id int64) error {
		q := store.New(tx)
		for _, row := range rows {
			err := q.InsertRelation(ctx, store.InsertRelationParams{ArtifactID: id, Ordinal: int32(row.Ordinal), Kind: row.Kind, RawCode: row.RawCode, RawLabel: row.RawLabel, Method: row.Method, Evidence: row.Evidence, TargetVbplID: row.TargetVBPLID, TargetNumber: row.TargetNumber, SourceNodeID: row.SourceNodeID, TargetNodeID: row.TargetNodeID})
			if err != nil {
				return fmt.Errorf("insert relation: %w", err)
			}
		}
		return nil
	}, nil
}

func (*Stage) Resolve(ctx context.Context, env stage.Env, run stage.Run, _ stage.Item, art artifact.Result) (stage.Resolution, error) {
	var rows []relation
	if err := readJSON(filepath.Join(env.Artifacts.Abs(art.Path), "relations.json"), &rows); err != nil {
		return stage.Resolution{}, err
	}
	var report relationReport
	if err := readJSON(filepath.Join(env.Artifacts.Abs(art.Path), "report.json"), &report); err != nil {
		return stage.Resolution{}, err
	}
	entries, err := discover.ExpectedSet(ctx, env.DB, run)
	if err != nil {
		return stage.Resolution{}, fmt.Errorf("load expected documents: %w", err)
	}
	expected := make(map[string]bool, len(entries))
	for _, entry := range entries {
		expected[entry.Key] = true
	}
	return stage.Resolution{Gaps: report.resolveGaps(rows, expected)}, nil
}

func verifyFetch(path, expected string) error {
	sum, err := artifact.Verify(path)
	if err != nil {
		return stage.Retryable(fmt.Errorf("verify fetch artifact: %w", err))
	}
	if sum != expected {
		return stage.Retryable(fmt.Errorf("fetch artifact hash mismatch: got %s, want %s", sum, expected))
	}
	return nil
}

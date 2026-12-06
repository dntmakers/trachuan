package chunk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type Stage struct{}

func New() *Stage { return &Stage{} }

func (*Stage) Name() string { return "chunk" }

func (*Stage) Recipe(stage.Snapshot) string { return Recipe2().Hash() }

func inputHash(key, fetch, extract string) string {
	return stage.RecipeHash("chunk-input", "1", key, fetch, extract)
}

func (s *Stage) Plan(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, error) {
	if run.Snapshot.ExtractRecordContract == stage.ExtractRecordComponents || run.Snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
		tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
		if err != nil {
			return nil, fmt.Errorf("begin chunk planning: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		items, err := s.PlanInTransaction(ctx, env, tx, run)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit chunk planning: %w", err)
		}
		return items, nil
	}
	q := store.New(env.DB)
	active, err := membership.FinalActiveKeys(ctx, q, run.ID, run.Snapshot.SourceList)
	if err != nil {
		return nil, err
	}
	return planChunk(ctx, q, run.ID, active)
}

func (s *Stage) PlanInTransaction(ctx context.Context, env stage.Env, tx pgx.Tx, run stage.Run) ([]stage.Item, error) {
	if run.Snapshot.ExtractRecordContract != stage.ExtractRecordComponents && run.Snapshot.ExtractRecordContract != stage.ExtractRecordComponentsV2 {
		return s.Plan(ctx, env, run)
	}
	authority, err := fetch.ComponentServingAuthorityInTransaction(ctx, tx, run)
	if err != nil {
		return nil, err
	}
	return planChunk(ctx, store.New(tx), run.ID, authority.Active)
}

func planChunk(ctx context.Context, q *store.Queries, runID int64, active map[string]bool) ([]stage.Item, error) {
	inputs, err := q.ListChunkInputs(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("list chunk inputs: %w", err)
	}
	items := make([]stage.Item, 0, len(inputs))
	for _, in := range inputs {
		if active != nil && !active[in.ItemKey] {
			continue
		}
		items = append(items, stage.Item{Key: in.ItemKey, InputHash: inputHash(in.ItemKey, in.FetchSha256, in.ExtractSha256)})
	}
	return items, nil
}

func verifyInput(env stage.Env, path, expected string) error {
	hash, err := artifact.Verify(env.Artifacts.Abs(path))
	if err != nil {
		return fmt.Errorf("verify input artifact: %w", err)
	}
	if hash != expected {
		return fmt.Errorf("input manifest hash mismatch")
	}
	return nil
}
func decode(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read artifact: %w", err)
	}
	if err = json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("decode artifact: %w", err)
	}
	return nil
}

func (s *Stage) Process(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	in, err := store.New(env.DB).GetChunkInput(ctx, store.GetChunkInputParams{RunID: run.ID, ItemKey: item.Key})
	if err != nil {
		if run.Snapshot.ExtractRecordContract == stage.ExtractRecordComponents || run.Snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
			if pendingErr := fetch.ComponentFetchPending(ctx, env, run, item.Key); pendingErr != nil {
				return stage.Output{}, pendingErr
			}
		}
		return stage.Output{}, fmt.Errorf("load chunk input: %w", err)
	}
	if in.FetchKey != item.Key || in.ExtractKey != item.Key {
		return stage.Output{}, fmt.Errorf("chunk input lineage mismatch for %q", item.Key)
	}
	if inputHash(item.Key, in.FetchSha256, in.ExtractSha256) != item.InputHash {
		return stage.Output{}, fmt.Errorf("chunk input changed for %q", item.Key)
	}
	var file File
	var coverage Coverage
	if run.Snapshot.ExtractRecordContract == stage.ExtractRecordComponents || run.Snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
		committed, verifyErr := fetch.ReadCommittedComponent(ctx, env, run, item.Key, in.ExtractSha256)
		if verifyErr != nil {
			return stage.Output{}, fmt.Errorf("chunk committed extract: %w", verifyErr)
		}
		if committed.Diagnostic || committed.Document == nil {
			return stage.Output{}, fmt.Errorf("chunk cannot serve absent component for %q", item.Key)
		}
		if committed.FetchSHA256 != in.FetchSha256 {
			return stage.Output{}, fmt.Errorf("chunk committed fetch changed for %q", item.Key)
		}
		var nodes []Node
		if err = json.Unmarshal(committed.Provisions, &nodes); err != nil {
			return stage.Output{}, fmt.Errorf("decode committed provisions: %w", err)
		}
		doc := committed.Document
		file, coverage, err = Split(nodes, Meta{Key: item.Key, Number: doc.Number, Title: doc.Title, DocType: doc.DocType, EffFrom: doc.EffFrom, IssueDate: doc.IssueDate}, Recipe2())
	} else {
		for _, x := range []struct{ path, hash string }{{in.FetchPath, in.FetchSha256}, {in.ExtractPath, in.ExtractSha256}} {
			if err = verifyInput(env, x.path, x.hash); err != nil {
				return stage.Output{}, err
			}
		}
		if err = checkExtractLineageForSnapshot(env.Artifacts.Abs(in.ExtractPath), in.FetchSha256, in.ExtractInputHash, run.Snapshot, in.ExtractRecipeHash); err != nil {
			return stage.Output{}, fmt.Errorf("chunk input lineage: %w", err)
		}
		file, coverage, err = chunkInputs(env.Artifacts.Abs(in.FetchPath), env.Artifacts.Abs(in.ExtractPath), item.Key)
	}
	if err != nil {
		return stage.Output{}, err
	}
	file.FetchSHA256, file.ExtractSHA256 = in.FetchSha256, in.ExtractSha256
	art, err := env.Artifacts.Publish(ctx, s.Name(), item.InputHash, s.Recipe(run.Snapshot), func(dir string) error {
		for _, entry := range []struct {
			name  string
			value any
		}{{"chunks.json", file}, {"coverage.json", coverage}} {
			data, marshalErr := json.Marshal(entry.value)
			if marshalErr != nil {
				return fmt.Errorf("encode %s: %w", entry.name, marshalErr)
			}
			if writeErr := os.WriteFile(filepath.Join(dir, entry.name), data, 0600); writeErr != nil {
				return fmt.Errorf("write %s: %w", entry.name, writeErr)
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return stage.Output{}, fmt.Errorf("publish chunk artifact: %w", err)
	}
	return stage.Output{Artifact: &art, State: "done"}, nil
}

func chunkInputs(fetchDir, extractDir, key string) (File, Coverage, error) {
	doc, err := fetch.ReadDocument(fetchDir, key)
	if err != nil {
		return File{}, Coverage{}, fmt.Errorf("read fetch document: %w", err)
	}
	var nodes []Node
	if err = decode(filepath.Join(extractDir, "provisions.json"), &nodes); err != nil {
		return File{}, Coverage{}, err
	}
	return Split(nodes, Meta{Key: key, Number: doc.Number, Title: doc.Title, DocType: doc.DocType, EffFrom: doc.EffFrom, IssueDate: doc.IssueDate}, Recipe2())
}

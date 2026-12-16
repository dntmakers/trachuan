package eval

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

const gapInventoryFile = "gap-inventory.json"
const gapInventoryLimit = 16 * 1024 * 1024

type inventoryRow [4]string

func canonicalGapInventory(rows []store.Gap, item string, evaluated []stage.Gap) ([]byte, error) {
	entries := make([]inventoryRow, 0, len(rows)+len(evaluated))
	for _, row := range rows {
		if row.Stage == "evidence" || row.Stage == "eval" {
			continue
		}
		entries = append(entries, inventoryRow{row.Stage, row.ItemKey, row.Kind, row.Detail})
	}
	for _, gap := range evaluated {
		entries = append(entries, inventoryRow{"eval", item, gap.Kind, gap.Detail})
	}
	return encodeGapInventory(entries)
}

func EncodeGapInventory(rows []store.Gap) ([]byte, error) {
	entries := make([]inventoryRow, 0, len(rows))
	for _, row := range rows {
		if row.Stage != "evidence" {
			entries = append(entries, inventoryRow{row.Stage, row.ItemKey, row.Kind, row.Detail})
		}
	}
	return encodeGapInventory(entries)
}

func encodeGapInventory(entries []inventoryRow) ([]byte, error) {
	for _, row := range entries {
		if !slices.Contains([]string{"discover", "expand", "fetch", "extract", "relate", "chunk", "embed", "build", "eval"}, row[0]) || row[1] == "" || detector.ValidateKind(row[2]) != nil {
			return nil, fmt.Errorf("invalid gap inventory identity")
		}
		for _, field := range row {
			if !utf8.ValidString(field) || strings.ContainsRune(field, 0) {
				return nil, fmt.Errorf("invalid gap inventory string")
			}
		}
	}
	slices.SortFunc(entries, func(a, b inventoryRow) int { return slices.Compare(a[:], b[:]) })
	for i := 1; i < len(entries); i++ {
		if entries[i] == entries[i-1] {
			return nil, fmt.Errorf("duplicate gap inventory row")
		}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return nil, fmt.Errorf("encode gap inventory: %w", err)
	}
	if len(data) > gapInventoryLimit {
		return nil, fmt.Errorf("gap inventory exceeds size limit")
	}
	return data, nil
}

func inventoryHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func upstreamInventory(ctx context.Context, env stage.Env, run stage.Run) ([]byte, error) {
	if run.Snapshot.GapPolicy == nil || run.Snapshot.GapPolicy.ValidateOptedIn() != nil {
		return nil, fmt.Errorf("invalid evaluation gap policy")
	}
	rows, err := store.New(env.DB).ListRunGapsByRun(ctx, run.ID)
	if err != nil {
		return nil, fmt.Errorf("read evaluation gaps: %w", err)
	}
	return canonicalGapInventory(rows, run.Country+"/"+run.Rel, nil)
}

func (s *Stage) checkFrozenInput(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result, previous ...[]byte) error {
	var base string
	var err error
	if len(previous) > 0 {
		base, err = s.inputHashWithPrevious(art, run, previous[0], true)
	} else {
		base, err = s.inputHash(art, run)
	}
	if err != nil {
		return err
	}
	if run.Snapshot.GapPolicy == nil {
		if base != item.InputHash {
			return fmt.Errorf("evaluation input mismatch")
		}
		return nil
	}
	upstream, err := upstreamInventory(ctx, env, run)
	if err != nil {
		return err
	}
	if stage.RecipeHash("eval-gap-input", "1", base, inventoryHash(upstream)) != item.InputHash {
		return fmt.Errorf("evaluation gap input mismatch")
	}
	return nil
}

func (s *Stage) frozenInventory(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result, report evaluation.Report) ([]byte, error) {
	if run.Snapshot.GapPolicy == nil {
		return nil, nil
	}
	rows, err := store.New(env.DB).ListRunGapsByRun(ctx, run.ID)
	if err != nil {
		return nil, fmt.Errorf("read evaluation gaps: %w", err)
	}
	upstream, err := canonicalGapInventory(rows, item.Key, nil)
	if err != nil {
		return nil, err
	}
	base, err := s.inputHash(art, run)
	if err != nil {
		return nil, err
	}
	if stage.RecipeHash("eval-gap-input", "1", base, inventoryHash(upstream)) != item.InputHash {
		return nil, fmt.Errorf("evaluation gap input changed")
	}
	return canonicalGapInventory(rows, item.Key, reportGaps(report))
}

func ReadVerifiedGapInventory(dir, manifestHash string) ([]byte, error) {
	return ReadVerifiedMemberContext(context.Background(), dir, manifestHash, gapInventoryFile)
}

func ReadVerifiedMember(dir, manifestHash, name string) ([]byte, error) {
	return ReadVerifiedMemberContext(context.Background(), dir, manifestHash, name)
}

func ReadVerifiedMemberContext(ctx context.Context, dir, manifestHash, name string) ([]byte, error) {
	if name != gapInventoryFile && name != "report.json" && name != "findings.json" {
		return nil, fmt.Errorf("invalid proof member name")
	}
	listed, _, data, err := artifact.ReadVerifiedMemberBoundedStrict(ctx, dir, name, manifestHash, 1<<20, gapInventoryLimit)
	if err != nil {
		return nil, fmt.Errorf("verify %s: %w", name, err)
	}
	if !listed {
		return nil, fmt.Errorf("manifest missing %s", name)
	}
	return data, nil
}

func ReadVerifiedEvalInputs(ctx context.Context, dir, manifestHash string) ([]byte, []byte, error) {
	report, err := ReadVerifiedMemberContext(ctx, dir, manifestHash, "report.json")
	if err != nil {
		return nil, nil, err
	}
	inventory, err := ReadVerifiedMemberContext(ctx, dir, manifestHash, gapInventoryFile)
	if err != nil {
		return nil, nil, err
	}
	return report, inventory, nil
}

func (s *Stage) resolveGapInventory(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result, report evaluation.Report, verifiedBuild ...build.VerifiedBuild) (stage.Resolution, []byte, error) {
	if run.Snapshot.GapPolicy.ValidateOptedIn() != nil {
		return stage.Resolution{}, nil, fmt.Errorf("invalid evaluation gap policy")
	}
	var buildArtifact artifact.Result
	var err error
	if len(verifiedBuild) != 0 {
		var valid bool
		var record build.BuildRecord
		buildArtifact, record, valid = verifiedBuild[0].Values()
		if !valid || !verifiedBuild[0].ValidFor(run) || record.Country != run.Country || record.Rel != run.Rel {
			return stage.Resolution{}, nil, fmt.Errorf("unverified build handoff")
		}
	} else {
		buildArtifact, err = s.lookupBuild(ctx, env, run)
		if err != nil {
			return stage.Resolution{}, nil, err
		}
	}
	if err = s.checkFrozenInput(ctx, env, run, item, buildArtifact); err != nil {
		return stage.Resolution{}, nil, err
	}
	inventory, err := ReadVerifiedMemberContext(ctx, env.Artifacts.Abs(art.Path), art.SHA256, gapInventoryFile)
	if err != nil {
		return stage.Resolution{}, nil, fmt.Errorf("read gap inventory: %w", err)
	}
	gaps := reportGaps(report)
	rows, err := store.New(env.DB).ListRunGapsByRun(ctx, run.ID)
	if err != nil {
		return stage.Resolution{}, nil, fmt.Errorf("read evaluation gaps: %w", err)
	}
	if err = compareGapInventory(rows, item.Key, inventory, gaps); err != nil {
		return stage.Resolution{}, nil, err
	}
	return stage.Resolution{Gaps: gaps, LockRunExclusive: true, RunRows: func(ctx context.Context, tx pgx.Tx) error {
		return verifyGapInventory(ctx, tx, run, item.Key, inventory, gaps)
	}}, inventory, nil
}

func verifyGapInventory(ctx context.Context, tx pgx.Tx, run stage.Run, item string, data []byte, gaps []stage.Gap) error {
	rows, err := store.New(tx).ListRunGapsByRun(ctx, run.ID)
	if err != nil {
		return fmt.Errorf("read gap inventory: %w", err)
	}
	return compareGapInventory(rows, item, data, gaps)
}

func compareGapInventory(rows []store.Gap, item string, data []byte, gaps []stage.Gap) error {
	actual, err := canonicalGapInventory(rows, item, gaps)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, data) {
		return fmt.Errorf("gap inventory differs from run")
	}
	for _, row := range rows {
		if row.Stage != "eval" {
			continue
		}
		found := false
		for _, gap := range gaps {
			if row.ItemKey == item && row.Kind == gap.Kind && row.Detail == gap.Detail {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("existing evaluation gap differs from report")
		}
	}
	return nil
}

package stage

import (
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

type componentCommitCheck struct {
	inactive  bool
	authority func(context.Context) error
}

type plannedComponentCommit struct {
	inputHash string
	component membership.PlannedComponent
}

func checkComponentCommit(ctx context.Context, q *store.Queries, c *Commit) (componentCommitCheck, error) {
	var none componentCommitCheck
	if c.Stage != "extract" {
		return none, nil
	}
	run, err := q.GetBatchRun(ctx, c.RunID)
	if err != nil {
		return none, fmt.Errorf("load commit run: %w", err)
	}
	var declaration struct {
		Contract string `json:"extract_record_contract"`
	}
	if err = json.Unmarshal(run.Snapshot, &declaration); err != nil {
		return none, fmt.Errorf("decode commit contract: %w", err)
	}
	if declaration.Contract != ExtractRecordComponentsV2 {
		return none, nil
	}
	var snapshot Snapshot
	if err = json.Unmarshal(run.Snapshot, &snapshot); err != nil {
		return none, fmt.Errorf("decode commit snapshot: %w", err)
	}
	if _, err = ExtractContract(snapshot, c.RecipeHash); err != nil {
		return none, err
	}
	planned, err := readPlannedComponentCommit(ctx, q, c, snapshot)
	if err != nil {
		return none, err
	}
	if planned.component.Action == "inactive" && isSourceDataGap(c) {
		c.State, c.Gaps = "failed", nil
	}
	if isFencedFailure(c, planned.component.Action) {
		return none, nil
	}
	if c.Artifact != nil && c.Artifact.InputHash != planned.inputHash {
		return none, fmt.Errorf("component artifact input differs from planned input")
	}
	check := componentCommitCheck{inactive: planned.component.Action == "inactive"}
	if check.inactive {
		if err = checkInactiveCommitShape(c, snapshot); err != nil {
			return none, err
		}
	} else if err = checkTerminalCommitShape(c, snapshot, planned); err != nil {
		return none, err
	}
	check.authority = func(ctx context.Context) error {
		return checkComponentCommitAuthority(ctx, q, c, snapshot, planned)
	}
	return check, nil
}

func readPlannedComponentCommit(ctx context.Context, q *store.Queries, c *Commit, snapshot Snapshot) (plannedComponentCommit, error) {
	var empty plannedComponentCommit
	row, err := q.GetComponentPlannedIdentity(ctx, store.GetComponentPlannedIdentityParams{RunID: c.RunID, ItemKey: c.ItemKey})
	if err != nil {
		return empty, fmt.Errorf("read component planned identity: %w", err)
	}
	if row.InputHash == nil || row.RecipeHash == nil || *row.RecipeHash != snapshot.Recipes["extract"] {
		return empty, fmt.Errorf("invalid component planned identity")
	}
	component, err := membership.NewPlannedComponent(row.ComponentAction, row.ComponentScopeHash, row.ComponentFetchSha256)
	if err != nil {
		return empty, err
	}
	return plannedComponentCommit{inputHash: *row.InputHash, component: component}, nil
}

func isFencedFailure(c *Commit, action string) bool {
	if c.Artifact != nil || c.ArtifactRows != nil || c.RunRows != nil || len(c.Observations) != 0 {
		return false
	}
	switch c.State {
	case "failed":
		return len(c.Gaps) == 0
	case "gap":
		return action != "inactive" && isSourceDataGap(c)
	}
	return false
}

func isSourceDataGap(c *Commit) bool {
	return c.State == "gap" && c.Artifact == nil && c.ArtifactRows == nil && c.RunRows == nil && len(c.Observations) == 0 && len(c.Gaps) == 1 && c.Gaps[0].Kind == "invalid_source_data" && c.Gaps[0].Detail == trimRunes(c.Message, 200)
}

func checkTerminalCommitShape(c *Commit, snapshot Snapshot, planned plannedComponentCommit) error {
	if planned.component.Action == "absent" && planned.inputHash != ComponentAbsentInputHash(c.ItemKey, snapshot.DOCXAppendices.RegistrySHA256) {
		return fmt.Errorf("component absent identity mismatch")
	}
	if c.State == "gap" && (planned.component.Action != "present" || c.Artifact != nil || len(c.Gaps) != 1 || c.Gaps[0] != (Gap{Kind: "tree_too_large"})) {
		return fmt.Errorf("invalid component gap")
	}
	return nil
}

func checkInactiveCommitShape(c *Commit, snapshot Snapshot) error {
	registrations, err := source.ParseDOCXAppendices([]byte(snapshot.DOCXAppendices.RegistryYAML))
	if err != nil {
		return err
	}
	var expected []Gap
	for _, entry := range registrations {
		if entry.Key == c.ItemKey {
			expected = append(expected, Gap{Kind: "appendix_registration_stale", Detail: "appendix:" + entry.ID + ":inactive membership"})
		}
	}
	if len(expected) == 0 {
		return fmt.Errorf("inactive key has no registered diagnostic")
	}
	if c.State != "gap" || c.Artifact != nil || c.ArtifactRows != nil || c.RunRows != nil || len(c.Sources) != 0 || len(c.Observations) != 0 || len(c.Requests) != 0 || len(c.Gaps) != len(expected) {
		return fmt.Errorf("invalid inactive diagnostic")
	}
	byKey := make(map[string]Gap, len(expected))
	for _, gap := range c.Gaps {
		if _, exists := byKey[gap.Detail]; exists {
			return fmt.Errorf("duplicate inactive diagnostic")
		}
		byKey[gap.Detail] = gap
	}
	for _, gap := range expected {
		if actual, ok := byKey[gap.Detail]; !ok || actual != gap {
			return fmt.Errorf("inactive diagnostic gap mismatch")
		}
	}
	return nil
}

func checkComponentCommitAuthority(ctx context.Context, q *store.Queries, c *Commit, snapshot Snapshot, planned plannedComponentCommit) error {
	item, err := membership.ReadComponentItem(ctx, q, c.RunID, snapshot.SourceList, snapshot.Stages, snapshot.Recipes["fetch"], c.ItemKey, planned.component)
	if err != nil {
		return fmt.Errorf("read component commit authority: %w", err)
	}
	if planned.component.Action == "inactive" && planned.inputHash != ComponentInactiveInputHash(c.ItemKey, item.Identity, item.Input.Sha256, snapshot.DOCXAppendices.RegistrySHA256) {
		return fmt.Errorf("inactive planned identity mismatch")
	}
	return nil
}

package membership

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

var ErrComponentChanged = errors.New("component authority changed")

type ComponentItem struct {
	Action   string
	Identity string
	Scope    string
	Input    store.GetExtractInputRow
}

type PlannedComponent struct {
	Action   string
	Scope    string
	FetchSHA string
}

func NewPlannedComponent(action, scope, fetchSHA *string) (PlannedComponent, error) {
	invalid := fmt.Errorf("invalid component planned identity")
	if action == nil || scope == nil || !componentDigest(*scope) {
		return PlannedComponent{}, invalid
	}
	planned := PlannedComponent{Action: *action, Scope: *scope}
	switch planned.Action {
	case "absent":
		if fetchSHA != nil {
			return PlannedComponent{}, invalid
		}
	case "present", "inactive":
		if fetchSHA == nil || !componentDigest(*fetchSHA) {
			return PlannedComponent{}, invalid
		}
		planned.FetchSHA = *fetchSHA
	default:
		return PlannedComponent{}, fmt.Errorf("invalid component planned action")
	}
	return planned, nil
}

func ComponentScopeHash(finalHash, closeHash, key, action string) string {
	sum := sha256.Sum256([]byte("component-scope\x001\x00" + finalHash + "\x00" + closeHash + "\x00" + key + "\x00" + action))
	return hex.EncodeToString(sum[:])
}

func (a ComponentAuthority) Item(key string) (ComponentItem, error) {
	item := ComponentItem{Action: "absent"}
	input, present := a.Inputs[key]
	if present {
		item.Input, item.Action = input, "inactive"
		if a.Active[key] {
			item.Action = "present"
		}
	}
	if item.Action == "inactive" {
		identity, err := a.MembershipIdentity(key)
		if err != nil {
			return ComponentItem{}, err
		}
		item.Identity = identity
	}
	item.Scope = ComponentScopeHash(a.FinalHash, a.CloseHash, key, item.Action)
	return item, nil
}

func ReadComponentItem(ctx context.Context, q *store.Queries, runID int64, sourceList []byte, stages []string, fetchRecipe, key string, planned PlannedComponent) (ComponentItem, error) {
	item, err := readComponentItem(ctx, q, runID, sourceList, stages, fetchRecipe, key, planned)
	if err != nil {
		return ComponentItem{}, err
	}
	if item.Action != planned.Action {
		return ComponentItem{}, fmt.Errorf("%w: planned action %q, current %q", ErrComponentChanged, planned.Action, item.Action)
	}
	if item.Action != "absent" && item.Input.Sha256 != planned.FetchSHA {
		return ComponentItem{}, fmt.Errorf("%w: fetch digest differs from the planned digest", ErrComponentChanged)
	}
	return item, nil
}

func readComponentItem(ctx context.Context, q *store.Queries, runID int64, sourceList []byte, stages []string, fetchRecipe, key string, planned PlannedComponent) (ComponentItem, error) {
	list, err := source.Parse(sourceList)
	if err != nil {
		return ComponentItem{}, fmt.Errorf("parse component source list: %w", err)
	}
	if list.VBPL.SelectionVersion == 1 && componentDigest(fetchRecipe) && componentDigest(planned.Scope) {
		item, ok, fastErr := readBoundComponentItem(ctx, q, runID, fetchRecipe, key, planned)
		if fastErr != nil || ok {
			return item, fastErr
		}
	}
	authority, err := ReadComponentAuthority(ctx, q, runID, sourceList, stages, fetchRecipe)
	if err != nil {
		return ComponentItem{}, err
	}
	return authority.Item(key)
}

func readBoundComponentItem(ctx context.Context, q *store.Queries, runID int64, fetchRecipe, key string, planned PlannedComponent) (ComponentItem, bool, error) {
	scope, err := q.GetRunScopeHashes(ctx, runID)
	if err != nil {
		return ComponentItem{}, false, fmt.Errorf("read fetch scope: %w", err)
	}
	if scope.FinalHash == nil || scope.FetchCloseInputHash == nil || ComponentScopeHash(*scope.FinalHash, *scope.FetchCloseInputHash, key, planned.Action) != planned.Scope {
		return ComponentItem{}, false, nil
	}
	item := ComponentItem{Action: planned.Action, Scope: planned.Scope}
	row, err := q.GetComponentFetchItem(ctx, store.GetComponentFetchItemParams{RunID: runID, ItemKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return item, planned.Action == "absent", nil
	}
	if err != nil {
		return ComponentItem{}, false, fmt.Errorf("read component fetch item: %w", err)
	}
	if planned.Action == "absent" || row.State != "done" {
		return ComponentItem{}, false, nil
	}
	input, err := committedComponentFetch(store.ListComponentFetchInventoryRow(row), fetchRecipe)
	if err != nil {
		return ComponentItem{}, false, nil
	}
	item.Input = input
	if planned.Action == "inactive" {
		item.Identity = *scope.FinalHash
	}
	return item, true, nil
}

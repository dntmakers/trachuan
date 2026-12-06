package membership

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

type ComponentAuthority struct {
	Active               map[string]bool
	Inputs               map[string]store.GetExtractInputRow
	FinalHash, CloseHash string
	legacy               *legacyComponentProjection
}

type PendingFetchError struct{ Key string }

func (e *PendingFetchError) Error() string { return fmt.Sprintf("fetch item %q is pending", e.Key) }

func ReadComponentAuthority(ctx context.Context, q *store.Queries, runID int64, sourceList []byte, stages []string, fetchRecipe string) (ComponentAuthority, error) {
	var result ComponentAuthority
	list, err := source.Parse(sourceList)
	if err != nil {
		return result, fmt.Errorf("parse component source list: %w", err)
	}
	if list.VBPL.SelectionVersion == 0 {
		return readLegacyComponentAuthority(ctx, q, runID, sourceList, fetchRecipe)
	}
	if list.VBPL.SelectionVersion != 1 {
		return result, fmt.Errorf("component selection version is not supported")
	}
	if !componentDigest(fetchRecipe) {
		return result, fmt.Errorf("missing frozen fetch recipe")
	}
	phase := Seeds
	for _, name := range stages {
		if name == "expand" {
			phase = Expanded
			break
		}
	}
	origin, err := ReadPhase(ctx, q, runID, phase)
	if err != nil {
		return result, fmt.Errorf("read fetch membership: %w", err)
	}
	final, err := ReadPhase(ctx, q, runID, Final)
	if err != nil {
		return result, fmt.Errorf("read final membership: %w", err)
	}
	scope, err := q.GetRunScope(ctx, runID)
	if err != nil {
		return result, fmt.Errorf("read fetch scope: %w", err)
	}
	if scope.FetchCloseInputHash == nil {
		return result, fmt.Errorf("missing fetch close authority")
	}
	rows, err := q.ListComponentFetchInventory(ctx, runID)
	if err != nil {
		return result, fmt.Errorf("list component fetch inventory: %w", err)
	}
	expected, originKeys := make(map[string]bool), make(map[string]bool)
	for _, entry := range origin.Entries {
		if originKeys[entry.DocumentKey] {
			return result, fmt.Errorf("duplicate fetch membership key")
		}
		originKeys[entry.DocumentKey] = true
		if entry.Disposition != "source_replaced" {
			expected[entry.DocumentKey] = true
		}
	}
	finalKeys := make(map[string]bool)
	for _, entry := range final.Entries {
		if finalKeys[entry.DocumentKey] {
			return result, fmt.Errorf("duplicate final membership key")
		}
		finalKeys[entry.DocumentKey] = true
	}
	seen := make(map[string]bool)
	inputs := make(map[string]store.GetExtractInputRow)
	closeItems := make([]FetchCloseItem, 0, len(rows))
	for _, row := range rows {
		if seen[row.ItemKey] || !expected[row.ItemKey] {
			return result, fmt.Errorf("unexpected fetch inventory key")
		}
		seen[row.ItemKey] = true
		closeItems = append(closeItems, FetchCloseItem{Key: row.ItemKey, State: row.State, SHA256: row.Sha256})
		switch row.State {
		case "pending":
			return result, &PendingFetchError{Key: row.ItemKey}
		case "failed":
			return result, fmt.Errorf("fetch item %q failed", row.ItemKey)
		case "gap":
			if row.ArtifactID != nil || row.ArtifactStage != nil || row.ArtifactItemKey != nil || row.Path != nil || row.Sha256 != nil {
				return result, fmt.Errorf("fetch gap has artifact")
			}
		case "done":
			input, rowErr := committedComponentFetch(row, fetchRecipe)
			if rowErr != nil {
				return result, rowErr
			}
			inputs[row.ItemKey] = input
		default:
			return result, fmt.Errorf("unknown fetch item state")
		}
	}
	if len(seen) != len(expected) {
		return result, fmt.Errorf("incomplete fetch inventory")
	}
	closeHash, err := FetchCloseInputHash(origin.Hash, closeItems)
	if err != nil {
		return result, err
	}
	if closeHash != *scope.FetchCloseInputHash {
		return result, fmt.Errorf("fetch close authority mismatch")
	}
	active := make(map[string]bool)
	for _, entry := range final.Active {
		active[entry.DocumentKey] = true
		if !seen[entry.DocumentKey] {
			return result, fmt.Errorf("active member has no terminal fetch")
		}
	}
	return ComponentAuthority{Active: active, Inputs: inputs, FinalHash: final.Hash, CloseHash: closeHash}, nil
}

func componentDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func committedComponentFetch(row store.ListComponentFetchInventoryRow, fetchRecipe string) (store.GetExtractInputRow, error) {
	if row.ArtifactID == nil || row.ArtifactStage == nil || *row.ArtifactStage != "fetch" || row.ArtifactItemKey == nil || *row.ArtifactItemKey != row.ItemKey || row.ItemInputHash == nil || !componentDigest(*row.ItemInputHash) || row.ArtifactInputHash == nil || *row.ArtifactInputHash != *row.ItemInputHash || row.ItemRecipeHash == nil || *row.ItemRecipeHash != fetchRecipe || row.ArtifactRecipeHash == nil || *row.ArtifactRecipeHash != *row.ItemRecipeHash || row.Path == nil || *row.Path == "" || row.Sha256 == nil || !componentDigest(*row.Sha256) {
		return store.GetExtractInputRow{}, fmt.Errorf("invalid committed fetch artifact for %q", row.ItemKey)
	}
	return store.GetExtractInputRow{Path: *row.Path, Sha256: *row.Sha256}, nil
}

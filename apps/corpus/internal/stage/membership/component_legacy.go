package membership

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/store"
)

type legacyComponentProjection struct {
	sourceHash string
	expected   map[string]bool
	exclusions map[string][]string
}

func (p legacyComponentProjection) active(key string) bool {
	return p.expected[key] && len(p.exclusions[key]) == 0
}

func (p legacyComponentProjection) identity(key string) string {
	expected := "not_expected"
	if p.expected[key] {
		expected = "expected"
	}
	exclusions := p.exclusions[key]
	if exclusions == nil {
		exclusions = []string{}
	}
	encoded, _ := json.Marshal(exclusions)
	return legacyComponentHash("extract-components-legacy-membership", "1", key, p.sourceHash, expected, string(encoded))
}

func legacyComponentHash(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))
}

func (a ComponentAuthority) MembershipIdentity(key string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("empty component membership key")
	}
	if a.legacy != nil {
		return a.legacy.identity(key), nil
	}
	if !componentDigest(a.FinalHash) {
		return "", fmt.Errorf("missing component membership identity")
	}
	return a.FinalHash, nil
}

func readLegacyComponentAuthority(ctx context.Context, q *store.Queries, runID int64, sourceList []byte, fetchRecipe string) (ComponentAuthority, error) {
	if !componentDigest(fetchRecipe) {
		return ComponentAuthority{}, fmt.Errorf("missing frozen fetch recipe")
	}
	run, err := q.GetBatchRun(ctx, runID)
	if err != nil {
		return ComponentAuthority{}, fmt.Errorf("read frozen legacy run: %w", err)
	}
	var snapshot struct {
		SourceList     json.RawMessage
		SourceListHash string
		Recipes        map[string]string
	}
	if err = json.Unmarshal(run.Snapshot, &snapshot); err != nil {
		return ComponentAuthority{}, fmt.Errorf("decode frozen legacy snapshot: %w", err)
	}
	var supplied, frozen any
	if json.Unmarshal(sourceList, &supplied) != nil || json.Unmarshal(snapshot.SourceList, &frozen) != nil || !reflect.DeepEqual(supplied, frozen) || !componentDigest(snapshot.SourceListHash) || snapshot.Recipes["fetch"] != fetchRecipe {
		return ComponentAuthority{}, fmt.Errorf("legacy snapshot authority mismatch")
	}
	sourceHash := snapshot.SourceListHash
	raw, err := q.GetBuildInventory(ctx, runID)
	if err != nil {
		return ComponentAuthority{}, fmt.Errorf("read legacy inventory: %w", err)
	}
	rows, err := q.ListComponentFetchInventory(ctx, runID)
	if err != nil {
		return ComponentAuthority{}, fmt.Errorf("read legacy fetch inventory: %w", err)
	}
	return projectLegacyComponentInventory(raw, rows, sourceHash, fetchRecipe)
}

func projectLegacyComponentInventory(raw []byte, rows []store.ListComponentFetchInventoryRow, sourceHash, fetchRecipe string) (ComponentAuthority, error) {
	var inventory struct {
		Items []struct {
			Stage   string `json:"stage"`
			ItemKey string `json:"item_key"`
		} `json:"items"`
		Gaps []struct {
			ItemKey string `json:"item_key"`
			Kind    string `json:"kind"`
		} `json:"gaps"`
	}
	if !componentDigest(sourceHash) || !componentDigest(fetchRecipe) {
		return ComponentAuthority{}, fmt.Errorf("invalid legacy authority hash")
	}
	if err := json.Unmarshal(raw, &inventory); err != nil || inventory.Items == nil || inventory.Gaps == nil {
		return ComponentAuthority{}, fmt.Errorf("invalid legacy inventory")
	}
	p := &legacyComponentProjection{sourceHash: sourceHash, expected: map[string]bool{}, exclusions: map[string][]string{}}
	for _, item := range inventory.Items {
		if item.Stage != "fetch" {
			continue
		}
		if item.ItemKey == "" || p.expected[item.ItemKey] {
			return ComponentAuthority{}, fmt.Errorf("invalid legacy expected key")
		}
		p.expected[item.ItemKey] = true
	}
	gapSets := make(map[string]map[string]bool)
	for _, gap := range inventory.Gaps {
		if gap.Kind != "scope_removed" && gap.Kind != "withdrawn" {
			continue
		}
		if gap.ItemKey == "" {
			return ComponentAuthority{}, fmt.Errorf("empty legacy exclusion key")
		}
		if gapSets[gap.ItemKey] == nil {
			gapSets[gap.ItemKey] = map[string]bool{}
		}
		gapSets[gap.ItemKey][gap.Kind] = true
	}
	for key, set := range gapSets {
		for kind := range set {
			p.exclusions[key] = append(p.exclusions[key], kind)
		}
		sort.Strings(p.exclusions[key])
	}
	active := make(map[string]bool)
	for key := range p.expected {
		if p.active(key) {
			active[key] = true
		}
	}
	inputs := make(map[string]store.GetExtractInputRow)
	seen := make(map[string]bool)
	for _, row := range rows {
		if seen[row.ItemKey] || !p.expected[row.ItemKey] {
			return ComponentAuthority{}, fmt.Errorf("unexpected legacy fetch key")
		}
		seen[row.ItemKey] = true
		switch row.State {
		case "pending":
			return ComponentAuthority{}, &PendingFetchError{Key: row.ItemKey}
		case "failed":
			return ComponentAuthority{}, fmt.Errorf("legacy fetch item %q failed", row.ItemKey)
		case "gap":
			if row.ArtifactID != nil || row.ArtifactStage != nil || row.ArtifactItemKey != nil || row.Path != nil || row.Sha256 != nil {
				return ComponentAuthority{}, fmt.Errorf("legacy fetch gap has artifact")
			}
		case "done":
			if row.ArtifactID == nil || row.ArtifactStage == nil || *row.ArtifactStage != "fetch" || row.ArtifactItemKey == nil || *row.ArtifactItemKey != row.ItemKey || row.ItemInputHash == nil || !componentDigest(*row.ItemInputHash) || row.ArtifactInputHash == nil || *row.ArtifactInputHash != *row.ItemInputHash || row.ItemRecipeHash == nil || *row.ItemRecipeHash != fetchRecipe || row.ArtifactRecipeHash == nil || *row.ArtifactRecipeHash != *row.ItemRecipeHash || row.Path == nil || *row.Path == "" || row.Sha256 == nil || !componentDigest(*row.Sha256) {
				return ComponentAuthority{}, fmt.Errorf("invalid legacy fetch artifact for %q", row.ItemKey)
			}
			inputs[row.ItemKey] = store.GetExtractInputRow{Path: *row.Path, Sha256: *row.Sha256}
		default:
			return ComponentAuthority{}, fmt.Errorf("invalid legacy fetch state")
		}
	}
	if len(seen) != len(p.expected) {
		return ComponentAuthority{}, fmt.Errorf("incomplete legacy fetch inventory")
	}
	keys := make([]string, 0, len(p.expected)+len(p.exclusions))
	keySet := make(map[string]bool)
	for key := range p.expected {
		keySet[key] = true
	}
	for key := range p.exclusions {
		keySet[key] = true
	}
	for key := range keySet {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	identities := make([]string, 0, len(keys)+2)
	identities = append(identities, "legacy-component-projection", "1", sourceHash)
	for _, key := range keys {
		identities = append(identities, key, p.identity(key))
	}
	rowsJSON, err := json.Marshal(rows)
	if err != nil {
		return ComponentAuthority{}, err
	}
	return ComponentAuthority{Active: active, Inputs: inputs, FinalHash: legacyComponentHash(identities...), CloseHash: legacyComponentHash("legacy-component-fetch", "1", string(rowsJSON)), legacy: p}, nil
}

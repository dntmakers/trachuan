package membership

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestLegacyComponentProjection_Inventory(t *testing.T) {
	hash, path, fetch, key := strings.Repeat("a", 64), "artifact", "fetch", "vn:vbpl:1"
	id := int64(7)
	wrongStage := "extract"
	done := store.ListComponentFetchInventoryRow{ItemKey: key, State: "done", ArtifactID: &id, ItemInputHash: &hash, ItemRecipeHash: &hash, ArtifactStage: &fetch, ArtifactItemKey: &key, ArtifactInputHash: &hash, ArtifactRecipeHash: &hash, Path: &path, Sha256: &hash}
	wrong := done
	wrong.ArtifactStage = &wrongStage
	for _, tc := range []struct {
		name                   string
		inventory              string
		rows                   []store.ListComponentFetchInventoryRow
		valid, active, present bool
	}{
		{"active done", `{"items":[{"stage":"fetch","item_key":"vn:vbpl:1"}],"gaps":[]}`, []store.ListComponentFetchInventoryRow{done}, true, true, true},
		{"excluded retained done", `{"items":[{"stage":"fetch","item_key":"vn:vbpl:1"}],"gaps":[{"item_key":"vn:vbpl:1","kind":"withdrawn"}]}`, []store.ListComponentFetchInventoryRow{done}, true, false, true},
		{"terminal absent", `{"items":[{"stage":"fetch","item_key":"vn:vbpl:1"}],"gaps":[]}`, []store.ListComponentFetchInventoryRow{{ItemKey: key, State: "gap"}}, true, true, false},
		{"unexpected absent", `{"items":[],"gaps":[]}`, nil, true, false, false},
		{"pending", `{"items":[{"stage":"fetch","item_key":"vn:vbpl:1"}],"gaps":[]}`, []store.ListComponentFetchInventoryRow{{ItemKey: key, State: "pending"}}, false, false, false},
		{"missing inventory row", `{"items":[{"stage":"fetch","item_key":"vn:vbpl:1"}],"gaps":[]}`, nil, false, false, false},
		{"unlisted row", `{"items":[],"gaps":[]}`, []store.ListComponentFetchInventoryRow{done}, false, false, false},
		{"invalid retained artifact", `{"items":[{"stage":"fetch","item_key":"vn:vbpl:1"}],"gaps":[]}`, []store.ListComponentFetchInventoryRow{wrong}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := projectLegacyComponentInventory([]byte(tc.inventory), tc.rows, hash, hash)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if err == nil {
				_, present := a.Inputs[key]
				if a.Active[key] != tc.active || present != tc.present {
					t.Fatalf("active=%v present=%v", a.Active[key], present)
				}
			}
		})
	}
}

func TestLegacyComponentProjection_IdentityIgnoresOtherKeys(t *testing.T) {
	p := legacyComponentProjection{sourceHash: strings.Repeat("a", 64), expected: map[string]bool{"one": true, "two": true}, exclusions: map[string][]string{}}
	original := p.identity("one")
	p.exclusions["two"] = []string{"withdrawn"}
	delete(p.expected, "two")
	if got := p.identity("one"); got != original {
		t.Fatal("unrelated membership changed identity")
	}
	p.exclusions["one"] = []string{"scope_removed"}
	if got := p.identity("one"); got == original {
		t.Fatal("same-key exclusion did not change identity")
	}
	delete(p.exclusions, "one")
	delete(p.expected, "one")
	if got := p.identity("one"); got == original {
		t.Fatal("same-key expected status did not change identity")
	}
}

func TestLegacyComponentProjection_EligibilityAndIdentity(t *testing.T) {
	p := legacyComponentProjection{sourceHash: strings.Repeat("a", 64), expected: map[string]bool{"active": true, "withdrawn": true, "removed": true}, exclusions: map[string][]string{"withdrawn": {"withdrawn"}, "removed": {"scope_removed", "withdrawn"}}}
	for _, tc := range []struct {
		key                  string
		active               bool
		expected, exclusions string
	}{
		{"active", true, "expected", `[]`},
		{"withdrawn", false, "expected", `["withdrawn"]`},
		{"removed", false, "expected", `["scope_removed","withdrawn"]`},
		{"unexpected", false, "not_expected", `[]`},
	} {
		t.Run(tc.key, func(t *testing.T) {
			if got := p.active(tc.key); got != tc.active {
				t.Fatalf("active=%v", got)
			}
			want := sha256.Sum256([]byte(strings.Join([]string{"extract-components-legacy-membership", "1", tc.key, p.sourceHash, tc.expected, tc.exclusions}, "\x00")))
			if got := p.identity(tc.key); got != hex.EncodeToString(want[:]) {
				t.Fatalf("wrong legacy identity: %s", got)
			}
		})
	}
}

package retrieval

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecipeSupported_BothAbstentionStatuses(t *testing.T) {
	threshold := 0.5
	for _, base := range []Recipe{Recipe2(), Recipe3(), Recipe4(), Recipe5()} {
		for _, tc := range []struct {
			status string
			want   bool
		}{
			{"provisional-old-product", true},
			{"old-product+development", true},
			{"", false},
			{"other", false},
			{"PROVISIONAL-OLD-PRODUCT", false},
			{"Old-Product+Development", false},
			{" old-product+development", false},
			{"old-product+development\n", false},
			{"old-product development", false},
		} {
			for _, calibrated := range []bool{false, true} {
				recipe := base
				recipe.Abstention.Status = tc.status
				if calibrated {
					recipe.Abstention.Threshold = &threshold
					recipe.Abstention.CalibrationSHA256 = strings.Repeat("a", 64)
				}
				if got := recipe.Supported(); got != tc.want {
					t.Errorf("version %d status %q calibrated %t: supported %t, want %t", base.Version, tc.status, calibrated, got, tc.want)
				}
			}
		}
	}
}

func TestRecipeSupported_MissingStatusDecodesToRefusal(t *testing.T) {
	raw, err := json.Marshal(Recipe4())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields["abstention"].(map[string]any), "status")
	raw, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	var recipe Recipe
	if err = json.Unmarshal(raw, &recipe); err != nil || recipe.Supported() {
		t.Fatalf("recipe without a status: supported=%t err=%v", recipe.Supported(), err)
	}
}

func TestRecipeSupported_StatusDoesNotRelaxOtherFields(t *testing.T) {
	recipe := Recipe4()
	recipe.Abstention.Status = "old-product+development"
	recipe.DocumentCap++
	if recipe.Supported() {
		t.Fatal("accepted changed policy with the calibrated status")
	}
	recipe = Recipe4()
	recipe.Abstention.Status = "old-product+development"
	recipe.Abstention.Statistic = "other"
	if recipe.Supported() {
		t.Fatal("accepted changed statistic with the calibrated status")
	}
}

func TestRecipeStatus_ChangesHashWithinVersion(t *testing.T) {
	provisional, combined := Recipe4(), Recipe4()
	combined.Abstention.Status = "old-product+development"
	if provisional.Version != combined.Version || provisional.Hash() == combined.Hash() {
		t.Fatal("status must change the policy hash within one version")
	}
}

func TestRecipeStatus_OldRecipeJSONDecodes(t *testing.T) {
	raw, err := json.Marshal(Recipe4())
	if err != nil {
		t.Fatal(err)
	}
	var decoded Recipe
	if err = json.Unmarshal(raw, &decoded); err != nil || !decoded.Supported() || decoded.Abstention.Status != "provisional-old-product" {
		t.Fatalf("decoded=%+v err=%v", decoded.Abstention, err)
	}
}

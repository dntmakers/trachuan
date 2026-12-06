package detector

import "testing"

func TestGapProfilePins(t *testing.T) {
	for _, mode := range []string{"observe", "enforce"} {
		registry, recipe, err := GapProfilePins(mode)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = CheckedGapProfile(mode, registry, recipe); err != nil {
			t.Fatal(err)
		}
		if _, err = CheckedGapProfile(mode, "bad", recipe); err == nil {
			t.Fatal("accepted wrong registry")
		}
		if _, err = CheckedGapProfile(mode, registry, "bad"); err == nil {
			t.Fatal("accepted wrong recipe")
		}
	}
	if _, _, err := GapProfilePins("unknown"); err == nil {
		t.Fatal("accepted unknown mode")
	}
}

func TestFrozenGapProfileDoesNotShareMutableSpecs(t *testing.T) {
	first := frozenGapCrossSignal()
	second := frozenGapCrossSignal()
	if len(first) != 8 || len(second) != 8 {
		t.Fatalf("unexpected profile sizes %d %d", len(first), len(second))
	}
	first[0].Inputs[0] = "modified"
	if second[0].Inputs[0] == "modified" {
		t.Fatal("frozen profile shared mutable input")
	}
}

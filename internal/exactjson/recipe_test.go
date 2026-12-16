package exactjson

import "testing"

func TestValidRecipe_RejectsNonASCIIAndControlKeys(t *testing.T) {
	for _, raw := range []string{`{"é":1}`, `{"nested":{"K":1}}`, `{"ſ":1}`, `{"e\u0001":1}`} {
		if ValidRecipe([]byte(raw)) {
			t.Errorf("accepted %s", raw)
		}
	}
	if !ValidRecipe([]byte(`{" ":1,"~":2,"value":"é"}`)) {
		t.Fatal("rejected printable keys with Unicode value")
	}
}

func TestValidRecipe_RejectsNonObjects(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `"recipe"`, `42`} {
		if ValidRecipe([]byte(raw)) {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestValidRecipe_RejectsFoldedKeyCollisions(t *testing.T) {
	for _, raw := range []string{`{"a":1,"A":2}`, `{"k":1,"K":2}`, `{"s":1,"ſ":2}`, `{"nested":{"k":1,"K":2}}`} {
		if ValidRecipe([]byte(raw)) {
			t.Fatalf("accepted %s", raw)
		}
		if _, err := Object([]byte(raw)); err == nil {
			t.Fatalf("object accepted %s", raw)
		}
	}
	if !ValidRecipe([]byte(`{"a":1,"b":2}`)) {
		t.Fatal("rejected valid recipe")
	}
}

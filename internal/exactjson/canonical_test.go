package exactjson

import "testing"

func TestCanonicalJSONRejectsDuplicateKeysAtAnyDepth(t *testing.T) {
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":{"b":1,"b":2}}`, `[{"a":1,"a":2}]`, `{"a":1,"a":2}`} {
		if _, err := CanonicalJSON([]byte(raw)); err == nil {
			t.Fatalf("accepted duplicate keys in %s", raw)
		}
		if EqualJSON([]byte(raw), []byte(raw)) || MatchesJSON([]byte(raw), map[string]any{}) {
			t.Fatalf("comparison accepted duplicate keys in %s", raw)
		}
	}
}

func TestCanonicalJSONRejectsInvalidUnicode(t *testing.T) {
	for _, raw := range [][]byte{
		{'"', 0xff, '"'},
		[]byte(`"\ud800"`),
		[]byte(`"\udc00"`),
		[]byte(`"\ud800A"`),
	} {
		if _, err := CanonicalJSON(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	if _, err := CanonicalJSON([]byte(`"😀"`)); err != nil {
		t.Fatal(err)
	}
}

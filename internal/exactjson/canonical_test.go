package exactjson

import "testing"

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

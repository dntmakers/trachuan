package knowledge

import "testing"

func TestAmbiguousAnchors(t *testing.T) {
	anchors := []string{"dieu-1", "dieu-1~2", "dieu-1/khoan-1", "dieu-2~3/khoan-1", "dieu-3~x", "dieu-4~", "dieu-5"}
	got := AmbiguousAnchors(anchors)
	for _, tc := range []struct {
		anchor string
		want   bool
	}{
		{"dieu-1", true}, {"dieu-1~2", true}, {"dieu-1/khoan-1", true},
		{"dieu-2~3/khoan-1", true}, {"dieu-3~x", false}, {"dieu-4~", false}, {"dieu-5", false},
	} {
		if got[tc.anchor] != tc.want {
			t.Errorf("%q = %v, want %v", tc.anchor, got[tc.anchor], tc.want)
		}
	}
}

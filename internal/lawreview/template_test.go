package lawreview

import "testing"

func TestInitialPrivilege_AllowedCases(t *testing.T) {
	cases := []struct {
		oid          uint32
		kind         string
		member, want bool
	}{
		{16383, "i", false, true},
		{16383, "e", true, false},
		{16384, "e", true, true},
		{16384, "e", false, false},
		{16384, "i", true, false},
		{16384, "x", false, false},
	}
	for _, tc := range cases {
		if got := validInitialPrivilege(tc.oid, tc.kind, tc.member); got != tc.want {
			t.Errorf("oid=%d kind=%s member=%v got=%v", tc.oid, tc.kind, tc.member, got)
		}
	}
}

func TestCatalogSource_UnreadableCatalogFailsClosed(t *testing.T) {
	if _, _, err := catalogSource("pg_proc", false); err == nil {
		t.Fatal("unreadable catalog accepted")
	}
	source, column, err := catalogSource("pg_user_mapping", false)
	if err != nil || source != "pg_user_mappings" || column != "umid" {
		t.Fatalf("user mapping equivalent: %s %s %v", source, column, err)
	}
}

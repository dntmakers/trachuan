package migrate

import "testing"

func TestMigrationOwner_Identity(t *testing.T) {
	for _, tc := range []struct {
		name, database, current, session, owner string
		allowed                                 bool
	}{
		{"production owner", "auth", "auth_owner", "auth_owner", "auth_owner", true},
		{"production wrong owner", "auth", "other", "other", "other", false},
		{"different current role", "auth", "other", "auth_owner", "auth_owner", false},
		{"different session role", "auth", "auth_owner", "postgres", "auth_owner", false},
		{"different database owner", "auth", "auth_owner", "auth_owner", "postgres", false},
		{"test database owner", "test_20990101", "test_owner", "test_owner", "test_owner", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := migrationOwnerAllowed(tc.database, tc.current, tc.session, tc.owner); got != tc.allowed {
				t.Fatalf("owner allowed = %t, want %t", got, tc.allowed)
			}
		})
	}
}

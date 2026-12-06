package stage

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
)

func TestGapPolicy_ValidateClosedMigration(t *testing.T) {
	registryHash := detector.MigrationRegistryHash()
	for _, tc := range []struct {
		name    string
		policy  GapPolicy
		wantErr bool
	}{
		{"known observe", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}, false},
		{"known enforce", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "enforce"}}}, false},
		{"unknown name", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{{Name: "unknown/1", Kind: "knowledge_stale", Mode: "observe"}}}, true},
		{"wrong kind", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{{Name: "knowledge-stale/1", Kind: "other", Mode: "observe"}}}, true},
		{"unknown mode", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "skip"}}}, true},
		{"wrong hash", GapPolicy{RegistrySHA256: strings.Repeat("0", 64)}, true},
		{"duplicate", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}, {Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "enforce"}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.policy.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestGapPolicy_UnmarshalRejectsUnknownFields(t *testing.T) {
	var policy GapPolicy
	if err := json.Unmarshal([]byte(`{"registry_sha256":"hash","migrations":[],"extra":true}`), &policy); err == nil {
		t.Fatal("unknown policy field accepted")
	}
}

func TestSnapshot_HistoricalGapPolicyAbsenceAndFrozenPolicy(t *testing.T) {
	var historical Snapshot
	if err := json.Unmarshal([]byte(`{"Stages":["discover"]}`), &historical); err != nil || historical.GapPolicy != nil {
		t.Fatalf("historical policy = %+v, err = %v", historical.GapPolicy, err)
	}
	for _, data := range []string{`{"gap_policy":null}`, `{"GAP_POLICY":null}`, `{"GAP_POLICY":{}}`} {
		if err := json.Unmarshal([]byte(data), &historical); err == nil {
			t.Errorf("invalid gap policy key accepted: %s", data)
		}
	}
	policy := &GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	if err := policy.Validate(); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(Snapshot{GapPolicy: policy})
	if err != nil {
		t.Fatal(err)
	}
	var got Snapshot
	if err = json.Unmarshal(data, &got); err != nil || got.GapPolicy == nil || got.GapPolicy.Migrations[0].Mode != "observe" {
		t.Fatalf("round trip = %+v, err = %v", got.GapPolicy, err)
	}
}

func TestGapPolicy_ValidateOptedInRequiresExactlyOneMigration(t *testing.T) {
	registryHash := detector.MigrationRegistryHash()
	one := GapMigration{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}
	for _, tc := range []struct {
		name    string
		policy  GapPolicy
		wantErr bool
	}{
		{"one migration", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{one}}, false},
		{"empty list", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{}}, true},
		{"nil list", GapPolicy{RegistrySHA256: registryHash}, true},
		{"two entries", GapPolicy{RegistrySHA256: registryHash, Migrations: []GapMigration{one, {Name: "knowledge-stale/2", Kind: "knowledge_stale", Mode: "observe"}}}, true},
		{"wrong hash", GapPolicy{RegistrySHA256: strings.Repeat("0", 64), Migrations: []GapMigration{one}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.policy.ValidateOptedIn(); (err != nil) != tc.wantErr {
				t.Fatalf("ValidateOptedIn() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

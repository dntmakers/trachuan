package stage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/detector"
)

func ValidateJSONKeySpellings(fields map[string]json.RawMessage, exactKeys ...string) error {
	for key := range fields {
		for _, exact := range exactKeys {
			if key != exact && strings.EqualFold(key, exact) {
				return fmt.Errorf("JSON field %q must be spelled %q", key, exact)
			}
		}
	}
	return nil
}

type GapPolicy struct {
	RegistrySHA256 string         `json:"registry_sha256"`
	Migrations     []GapMigration `json:"migrations"`
}

type GapMigration struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Mode string `json:"mode"`
}

func (p *GapPolicy) UnmarshalJSON(data []byte) error {
	type policyAlias GapPolicy
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var decoded policyAlias
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing migration policy data")
		}
		return err
	}
	*p = GapPolicy(decoded)
	return nil
}

func (p GapPolicy) ValidateOptedIn() error {
	if err := p.Validate(); err != nil {
		return err
	}
	if len(p.Migrations) != 1 || p.Migrations[0].Name != detector.MigrationKnowledgeStaleV1 {
		return fmt.Errorf("opted-in gap policy needs exactly the %s migration", detector.MigrationKnowledgeStaleV1)
	}
	return nil
}

func (p GapPolicy) Validate() error {
	if p.Migrations == nil {
		return fmt.Errorf("migration policy list is missing")
	}
	if p.RegistrySHA256 != detector.MigrationRegistryHash() {
		return fmt.Errorf("migration registry hash mismatch")
	}
	specs := detector.MigrationSpecs()
	previous := ""
	for _, migration := range p.Migrations {
		if migration.Name <= previous {
			return fmt.Errorf("migration policy names are not uniquely sorted")
		}
		previous = migration.Name
		var spec *detector.MigrationSpec
		for i := range specs {
			if specs[i].Name == migration.Name {
				spec = &specs[i]
				break
			}
		}
		if spec == nil {
			return fmt.Errorf("unknown migration %q", migration.Name)
		}
		if migration.Kind != spec.Kind {
			return fmt.Errorf("migration %q has kind %q, want %q", migration.Name, migration.Kind, spec.Kind)
		}
		if !slices.Contains(spec.Modes, migration.Mode) {
			return fmt.Errorf("migration %q has unknown mode %q", migration.Name, migration.Mode)
		}
	}
	return nil
}

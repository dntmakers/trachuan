package detector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
)

const MigrationKnowledgeStaleV1 = "knowledge-stale/1"

type MigrationSpec struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind"`
	Modes []string `json:"modes"`
}

func MigrationSpecs() []MigrationSpec {
	return []MigrationSpec{{Name: MigrationKnowledgeStaleV1, Kind: "knowledge_stale", Modes: []string{"enforce", "observe"}}}
}

func MigrationRegistryHash() string {
	specs := MigrationSpecs()
	slices.SortFunc(specs, func(a, b MigrationSpec) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	data, err := json.Marshal(struct {
		Migrations []MigrationSpec `json:"migrations"`
	}{Migrations: specs})
	if err != nil {
		panic(fmt.Sprintf("marshal migration registry: %v", err))
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

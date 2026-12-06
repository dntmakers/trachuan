package releasechange

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSharedObservationVectors(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/observation-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name             string `json:"name"`
		Entry, State     json.RawMessage
		EntryJSON        *string `json:"entry_json"`
		StateJSON        *string `json:"state_json"`
		Row              []string
		Key, Fingerprint string
		Accept           bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			entry, state := []byte(tc.Entry), []byte(tc.State)
			if tc.EntryJSON != nil {
				entry = []byte(*tc.EntryJSON)
			}
			if tc.StateJSON != nil {
				state = []byte(*tc.StateJSON)
			}
			key, fingerprint, callErr := KnowledgeStaleHashes(entry, state, tc.Row)
			if (callErr == nil) != tc.Accept {
				t.Fatalf("error %v, accepted %v", callErr, tc.Accept)
			}
			if callErr == nil && (key != tc.Key || fingerprint != tc.Fingerprint) {
				t.Fatalf("key %s fingerprint %s", key, fingerprint)
			}
		})
	}
}

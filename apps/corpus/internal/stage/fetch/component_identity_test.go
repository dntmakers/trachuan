package fetch

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

func TestAppendixIdentity_SharedVectors(t *testing.T) {
	data, err := os.ReadFile("../../docx/testdata/appendix-node-identity.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name         string `json:"name"`
		Anchor       string `json:"anchor"`
		FileSHA256   string `json:"file_sha256"`
		Text         string `json:"text"`
		CanonicalHex string `json:"canonical_hex"`
		NodeID       string `json:"node_id"`
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			encoded, nodeID, identityErr := appendixIdentity(tc.Anchor, tc.FileSHA256, tc.Text)
			if identityErr != nil || hex.EncodeToString(encoded) != tc.CanonicalHex || nodeID != tc.NodeID {
				t.Fatalf("identity=%s bytes=%x err=%v", nodeID, encoded, identityErr)
			}
		})
	}
}

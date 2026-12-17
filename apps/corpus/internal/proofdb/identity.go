//go:build frameworksproof

package proofdb

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"unicode/utf8"

	"danny.vn/trachuan/internal/releaseverify"
)

type journalEntry struct {
	Version int    `json:"version"`
	Slot    uint32 `json:"slot"`
	Release string `json:"release"`
	Attempt string `json:"attempt"`
	Nonce   string `json:"nonce"`
	Cluster string `json:"cluster"`
	Name    string `json:"name"`
	Marker  string `json:"marker"`
}

func validID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validCluster(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == id
}

func newEntry(work, proof, rel, attempt string, slot uint32) (journalEntry, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return journalEntry{}, fmt.Errorf("create entry nonce: %w", err)
	}
	return entryWithNonce(work, proof, rel, attempt, slot, hex.EncodeToString(nonce))
}

func entryWithNonce(work, proof, rel, attempt string, slot uint32, nonce string) (journalEntry, error) {
	if !utf8.ValidString(work) || !filepath.IsAbs(work) || filepath.Clean(work) != work || !validID(proof) || !validID(attempt) || !validID(nonce) || !releaseverify.ValidFrameworksRelease(rel) {
		return journalEntry{}, fmt.Errorf("invalid proof database identity")
	}
	instance, err := json.Marshal(struct {
		Work    string `json:"work"`
		Proof   string `json:"proof"`
		Release string `json:"release"`
		Attempt string `json:"attempt"`
		Slot    uint32 `json:"slot"`
		Nonce   string `json:"nonce"`
	}{work, proof, rel, attempt, slot, nonce})
	if err != nil {
		return journalEntry{}, fmt.Errorf("encode identity: %w", err)
	}
	marker, err := json.Marshal(struct {
		RunKey   string `json:"run_key"`
		Instance string `json:"instance"`
	}{"vn/" + rel, string(instance)})
	if err != nil {
		return journalEntry{}, fmt.Errorf("encode marker: %w", err)
	}
	return journalEntry{Version: 1, Slot: slot, Release: rel, Attempt: attempt, Nonce: nonce, Name: fmt.Sprintf("frameworks_proof_%s_%d", proof, slot), Marker: string(marker)}, nil
}

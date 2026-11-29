package ocr

import (
	"encoding/json"
	"errors"
)

func proofPrefix(l *ledger, prefix ledgerPrefix, kind, key string) ([]ledgerRecord, error) {
	if l == nil || l.lock == nil || l.failed || len(l.records) == 0 || !validLedgerPrefix(prefix) || prefix.LedgerID != l.id || prefix.Sequence >= int64(len(l.records)) || !validHex(key, 64) || (kind != "vision" && kind != "check") {
		return nil, errors.New("invalid bundle prefix")
	}
	if err := l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); err != nil {
		return nil, err
	}
	if _, err := proofRecordsPrefix(l.id, l.records, prefix, kind, key); err != nil {
		return nil, err
	}
	attempts := map[string]bool{}
	for _, r := range l.records {
		if r.Kind == "vision" && kind == "vision" && r.Bundle == key || r.Kind == "claude" && kind == "check" && r.CheckKey == key {
			attempts[r.ID] = true
		}
	}
	for _, r := range l.records[prefix.Sequence+1:] {
		if (r.Kind == "vision" || r.Kind == "claude" || r.Kind == "supersede") && attempts[r.ID] || r.Kind == "send" && (r.Operation == "vision" || r.Operation == "checker") && attempts[r.Parent] {
			return nil, errors.New("bundle prefix superseded")
		}
	}
	return l.records[:prefix.Sequence+1], nil
}

func proofRecordsPrefix(id string, records []ledgerRecord, prefix ledgerPrefix, kind, key string) ([]ledgerRecord, error) {
	if len(records) == 0 || !validLedgerPrefix(prefix) || prefix.LedgerID != id || prefix.Sequence >= int64(len(records)) || !validHex(key, 64) || (kind != "vision" && kind != "check") {
		return nil, errors.New("invalid bundle prefix")
	}
	encoded, err := json.Marshal(records[prefix.Sequence])
	if err != nil || hashLine(encoded) != prefix.SHA256 {
		return nil, errors.New("bundle prefix mismatch")
	}
	result := records[:prefix.Sequence+1]
	if _, err = replayLedger(result); err != nil {
		return nil, err
	}
	return result, nil
}

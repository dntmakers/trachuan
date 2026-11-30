package ocr

import (
	"encoding/json"
	"errors"
)

type verifiedPrefix struct {
	reference ledgerPrefix
	kind      string
	key       string
	records   []ledgerRecord
}

func proofPrefix(l *ledger, prefix ledgerPrefix, kind, key string) (*verifiedPrefix, error) {
	if l == nil || l.lock == nil || l.failed || len(l.records) == 0 || !validLedgerPrefix(prefix) || prefix.LedgerID != l.id || prefix.Sequence >= int64(len(l.records)) || !validHex(key, 64) || (kind != "vision" && kind != "check") {
		return nil, errors.New("invalid bundle prefix")
	}
	verified, err := l.verifyStateRecords(l.head, len(l.records), l.head, uint64(len(l.records)-1))
	if err != nil {
		return nil, err
	}
	result, err := proofRecordsPrefix(verified, prefix, kind, key)
	if err != nil {
		return nil, err
	}
	attempts := map[string]bool{}
	for _, r := range verified.records {
		if r.Kind == "vision" && kind == "vision" && r.Bundle == key || (r.Kind == "claude" || r.Kind == "openai") && kind == "check" && r.CheckKey == key {
			attempts[r.ID] = true
		}
	}
	for _, r := range verified.records[prefix.Sequence+1:] {
		if kind == "check" && r.Kind == "agent_check" && r.CheckKey == key {
			return nil, errors.New("duplicate agent completion")
		}
		if (r.Kind == "vision" || r.Kind == "claude" || r.Kind == "openai" || r.Kind == "supersede") && attempts[r.ID] || r.Kind == "send" && (r.Operation == "vision" || r.Operation == "checker") && attempts[r.Parent] {
			return nil, errors.New("bundle prefix superseded")
		}
	}
	return result, nil
}

func proofRecordsPrefix(verified *verifiedRecords, prefix ledgerPrefix, kind, key string) (*verifiedPrefix, error) {
	if verified == nil || len(verified.records) == 0 || !validLedgerPrefix(prefix) || prefix.LedgerID != verified.id || prefix.Sequence >= int64(len(verified.records)) || !validHex(key, 64) || (kind != "vision" && kind != "check") {
		return nil, errors.New("invalid bundle prefix")
	}
	encoded, err := json.Marshal(verified.records[prefix.Sequence])
	if err != nil || hashLine(encoded) != prefix.SHA256 {
		return nil, errors.New("bundle prefix mismatch")
	}
	records := verified.records[:prefix.Sequence+1]
	if _, err = replayLedger(records); err != nil {
		return nil, err
	}
	return &verifiedPrefix{reference: prefix, kind: kind, key: key, records: records}, nil
}

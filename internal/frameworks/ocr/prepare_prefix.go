package ocr

import (
	"encoding/json"
	"errors"
)

func evidencePrefix(l *ledger, ids map[string]bool, terminal string) (ledgerPrefix, error) {
	if len(ids) == 0 {
		return ledgerPrefix{}, errors.New("missing evidence attempts")
	}
	seen := make(map[string]bool, len(ids))
	last := -1
	for i, record := range l.records {
		if record.Kind == terminal && ids[record.ID] {
			seen[record.ID] = true
			last = i
		}
	}
	if len(seen) != len(ids) {
		return ledgerPrefix{}, errors.New("missing evidence terminal")
	}
	encoded, err := json.Marshal(l.records[last])
	if err != nil {
		return ledgerPrefix{}, err
	}
	return ledgerPrefix{LedgerID: l.id, Sequence: int64(last), SHA256: hashLine(encoded)}, nil
}

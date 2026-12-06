package fetch

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/releasechanges"
)

type ComponentEmptyProof struct {
	GapsJSON    json.RawMessage
	PayloadJSON json.RawMessage
}

func verifyComponentEmptyProof(fields map[string]json.RawMessage, gaps json.RawMessage, proof *ComponentEmptyProof) error {
	if proof == nil {
		return fmt.Errorf("missing independent empty body proof")
	}
	payload := make(map[string]json.RawMessage)
	for name, value := range fields {
		switch name {
		case "selected_text_source", "text_source", "text_complete", "detector_inputs", "components":
		default:
			payload[name] = value
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	for _, pair := range [][2]json.RawMessage{{data, proof.PayloadJSON}, {gaps, proof.GapsJSON}} {
		a, errA := releasechanges.CanonicalPayload(append(append([]byte(`{"value":`), pair[0]...), '}'))
		b, errB := releasechanges.CanonicalPayload(append(append([]byte(`{"value":`), pair[1]...), '}'))
		if errA != nil || errB != nil || a != b {
			return fmt.Errorf("empty body proof mismatch")
		}
	}
	return nil
}

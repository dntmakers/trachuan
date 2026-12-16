package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releasechanges"
)

func checkReleaseEvidenceFindings(data []byte, expected string) error {
	if len(data) > 16*1024*1024 || sha256Hex(data) != expected {
		return fmt.Errorf("evidence findings exceed their limit or differ from the manifest")
	}
	if _, err := releasechanges.CanonicalPayload(data); err != nil {
		return fmt.Errorf("invalid evidence findings JSON: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("decode evidence findings: %w", err)
	}
	var schema int
	if err := json.Unmarshal(fields["schema"], &schema); err != nil {
		return fmt.Errorf("decode evidence findings schema: %w", err)
	}
	var policy *stage.GapPolicy
	for key := range fields {
		if strings.EqualFold(key, "gap_policy") {
			policy = &stage.GapPolicy{}
		}
	}
	if err := releasechange.RefuseUnsupportedGapPolicy(policy, schema); err != nil {
		return err
	}
	if _, err := releasechange.DecodeFindings(data); err != nil {
		return fmt.Errorf("decode evidence findings: %w", err)
	}
	return nil
}

package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releasechanges"
)

func checkReleaseEvidenceFindings(dir, expected string) error {
	file, err := os.Open(filepath.Join(dir, "findings.json"))
	if err != nil {
		return fmt.Errorf("read evidence findings: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 16*1024*1024+1))
	if err != nil {
		return fmt.Errorf("read evidence findings: %w", err)
	}
	if len(data) > 16*1024*1024 || sha256Hex(data) != expected {
		return fmt.Errorf("evidence findings exceed their limit or differ from the manifest")
	}
	if _, err = releasechanges.CanonicalPayload(data); err != nil {
		return fmt.Errorf("invalid evidence findings JSON: %w", err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("decode evidence findings: %w", err)
	}
	var schema int
	if err = json.Unmarshal(fields["schema"], &schema); err != nil {
		return fmt.Errorf("decode evidence findings schema: %w", err)
	}
	var policy *stage.GapPolicy
	for key := range fields {
		if strings.EqualFold(key, "gap_policy") {
			policy = &stage.GapPolicy{}
		}
	}
	if err = releasechange.RefuseUnsupportedGapPolicy(policy, schema); err != nil {
		return err
	}
	if _, err = releasechange.DecodeFindings(data); err != nil {
		return fmt.Errorf("decode evidence findings: %w", err)
	}
	return nil
}

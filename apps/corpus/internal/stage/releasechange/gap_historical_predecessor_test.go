package releasechange

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestHistoricalPredecessorExactLimit(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/historical-raw-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest struct {
			Rel                 string `json:"rel"`
			Previous            string `json:"previous"`
			BuildArtifactSHA256 string `json:"build_artifact_sha256"`
			Dump                struct {
				SHA256 string `json:"sha256"`
			} `json:"dump"`
			Report struct {
				SHA256 string `json:"sha256"`
			} `json:"report"`
		} `json:"manifest"`
		CurrentRel string `json:"current_rel"`
		Cases      []struct {
			Payload string
			Accept  bool
		} `json:"cases"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	binding := HistoricalFindingBindings{Release: fixture.Manifest.Rel, PreviousRelease: fixture.Manifest.Previous, CurrentRelease: fixture.CurrentRel,
		DumpSHA256: fixture.Manifest.Dump.SHA256, BuildArtifactSHA256: fixture.Manifest.BuildArtifactSHA256, ReportSHA256: fixture.Manifest.Report.SHA256}
	payload := []byte(fixture.Cases[0].Payload)
	const limit = 16 * 1024 * 1024
	payload = append(payload, bytes.Repeat([]byte{' '}, limit-len(payload))...)
	if _, err = ValidateHistoricalPredecessorWire(payload, binding); err != nil {
		t.Fatalf("exact limit refused: %v", err)
	}
	payload = append(payload, ' ')
	if _, err = ValidateHistoricalPredecessorWire(payload, binding); err == nil {
		t.Fatal("over-limit predecessor accepted")
	}
}

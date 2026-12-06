package stage

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
)

func checkProofFieldMultiplicity(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return fmt.Errorf("invalid snapshot object")
	}
	seen := false
	for d.More() {
		token, err = d.Token()
		if err != nil {
			return fmt.Errorf("read snapshot field: %w", err)
		}
		if token == "predecessor_proof" {
			if seen {
				return fmt.Errorf("duplicate predecessor proof")
			}
			seen = true
		}
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return fmt.Errorf("read snapshot value: %w", err)
		}
	}
	return nil
}

type PredecessorProof struct {
	Version        int    `json:"version"`
	State          string `json:"state"`
	Country        string `json:"country"`
	Rel            string `json:"rel"`
	ReportSHA256   string `json:"report_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	BundleSHA256   string `json:"bundle_sha256"`
	FindingsSHA256 string `json:"findings_sha256"`
	IdentitySHA256 string `json:"identity_sha256"`
	ArtifactSHA256 string `json:"artifact_sha256"`
}

func (p *PredecessorProof) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return fmt.Errorf("invalid predecessor proof object")
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		tok, err = d.Token()
		if err != nil {
			return fmt.Errorf("read predecessor proof key: %w", err)
		}
		key, ok := tok.(string)
		if !ok {
			return fmt.Errorf("invalid predecessor proof key")
		}
		if _, exists := fields[key]; exists {
			return fmt.Errorf("duplicate predecessor proof field %q", key)
		}
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return fmt.Errorf("read predecessor proof field: %w", err)
		}
		fields[key] = value
	}
	if _, err = d.Token(); err != nil {
		return fmt.Errorf("read predecessor proof: %w", err)
	}
	if _, err = d.Token(); err != io.EOF {
		return fmt.Errorf("invalid trailing predecessor proof data")
	}
	keys := []string{"version", "state", "country", "rel", "report_sha256", "manifest_sha256", "bundle_sha256", "findings_sha256", "identity_sha256", "artifact_sha256"}
	if len(fields) != len(keys) {
		return fmt.Errorf("invalid predecessor proof fields")
	}
	for _, key := range keys {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("missing predecessor proof field %q", key)
		}
	}
	type wire PredecessorProof
	var decoded wire
	if err = json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("decode predecessor proof: %w", err)
	}
	if err = PredecessorProof(decoded).Validate(); err != nil {
		return err
	}
	*p = PredecessorProof(decoded)
	return nil
}

func (p PredecessorProof) Validate() error {
	if p.Version != 1 || len(p.Country) != 2 || p.Country[0] < 'a' || p.Country[0] > 'z' || p.Country[1] < 'a' || p.Country[1] > 'z' {
		return fmt.Errorf("invalid predecessor proof version or country")
	}
	hashes := []string{p.ReportSHA256, p.ManifestSHA256, p.BundleSHA256, p.FindingsSHA256, p.IdentitySHA256, p.ArtifactSHA256}
	switch p.State {
	case "no_previous":
		if p.Rel != "none" {
			return fmt.Errorf("invalid absent predecessor release")
		}
		for _, h := range hashes {
			if h != "none" {
				return fmt.Errorf("invalid absent predecessor hash")
			}
		}
	case "signed":
		if p.Rel == "" || p.Rel == "none" {
			return fmt.Errorf("invalid signed predecessor release")
		}
		for i, h := range hashes {
			if (i == 3 || i == 4) && h == "none" {
				continue
			}
			if len(h) != 64 {
				return fmt.Errorf("invalid predecessor proof hash")
			}
			for _, c := range h {
				if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
					return fmt.Errorf("invalid predecessor proof hash")
				}
			}
			if _, err := hex.DecodeString(h); err != nil {
				return fmt.Errorf("decode predecessor hash: %w", err)
			}
		}
		if (p.FindingsSHA256 == "none") != (p.IdentitySHA256 == "none") {
			return fmt.Errorf("incomplete predecessor evidence")
		}
	default:
		return fmt.Errorf("invalid predecessor proof state")
	}
	return nil
}

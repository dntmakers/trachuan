package main

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func writeMutations(dir string, manifest, valid []byte, issuer, caRoot *x509.Certificate) error {
	tampered := bytes.Replace(manifest, []byte(`"sequence":1`), []byte(`"sequence":2`), 1)
	if bytes.Equal(tampered, manifest) {
		return errors.New("manifest sequence not found")
	}
	if err := os.WriteFile(filepath.Join(dir, "tampered-manifest.json"), tampered, 0644); err != nil {
		return err
	}
	for _, name := range []string{"legacy", "spoofed-legacy", "missing-proof", "proof-only"} {
		var bundle map[string]any
		if err := json.Unmarshal(valid, &bundle); err != nil {
			return err
		}
		material := bundle["verificationMaterial"].(map[string]any)
		if name == "legacy" || name == "spoofed-legacy" {
			if name == "legacy" {
				bundle["mediaType"] = "application/vnd.dev.sigstore.bundle.v0.2+json"
			}
			material["x509CertificateChain"] = map[string]any{"certificates": []any{material["certificate"], map[string]any{"rawBytes": issuer.Raw}, map[string]any{"rawBytes": caRoot.Raw}}}
			delete(material, "certificate")
		} else {
			entry := material["tlogEntries"].([]any)[0].(map[string]any)
			delete(entry, "inclusionPromise")
			if name == "proof-only" {
				delete(entry, "integratedTime")
			} else {
				delete(entry, "inclusionProof")
			}
		}
		data, err := json.Marshal(bundle)
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(dir, name+".json"), data, 0644); err != nil {
			return err
		}
	}
	return nil
}

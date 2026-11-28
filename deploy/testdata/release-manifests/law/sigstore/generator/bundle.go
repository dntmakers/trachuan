package main

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"

	"github.com/sigstore/sigstore-go/pkg/tlog"
)

func (g generator) sign(data []byte, c claims) ([]byte, error) {
	leaf, key, err := g.certificate(c)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		return nil, err
	}
	timestamp, err := g.virtual.TimestampResponse(sig)
	if err != nil {
		return nil, err
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	record := map[string]any{"apiVersion": "0.0.1", "kind": "hashedrekord", "spec": map[string]any{"data": map[string]any{"hash": map[string]any{"algorithm": "sha256", "value": hex.EncodeToString(digest[:])}}, "signature": map[string]any{"content": sig, "publicKey": map[string]any{"content": cert}}}}
	body, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	logID, err := g.virtual.RekorLogID()
	if err != nil {
		return nil, err
	}
	id, err := hex.DecodeString(logID)
	if err != nil {
		return nil, err
	}
	integrated := g.now.Unix()
	promise, err := g.virtual.RekorSignPayload(tlog.RekorPayload{Body: base64.StdEncoding.EncodeToString(body), IntegratedTime: integrated, LogIndex: 0, LogID: logID})
	if err != nil {
		return nil, err
	}
	proof, err := g.virtual.GetInclusionProof(body)
	if err != nil {
		return nil, err
	}
	proofHash, err := hex.DecodeString(*proof.RootHash)
	if err != nil {
		return nil, err
	}
	bundle := map[string]any{"mediaType": "application/vnd.dev.sigstore.bundle.v0.3+json", "verificationMaterial": map[string]any{"certificate": map[string]any{"rawBytes": leaf.Raw}, "tlogEntries": []any{map[string]any{"logIndex": "0", "logId": map[string]any{"keyId": id}, "kindVersion": map[string]any{"kind": "hashedrekord", "version": "0.0.1"}, "integratedTime": fmt.Sprint(integrated), "inclusionPromise": map[string]any{"signedEntryTimestamp": promise}, "inclusionProof": map[string]any{"logIndex": "0", "rootHash": proofHash, "treeSize": "1", "hashes": []any{}, "checkpoint": map[string]any{"envelope": *proof.Checkpoint}}, "canonicalizedBody": body}}, "timestampVerificationData": map[string]any{"rfc3161Timestamps": []any{map[string]any{"signedTimestamp": timestamp}}}}, "messageSignature": map[string]any{"messageDigest": map[string]any{"algorithm": "SHA2_256", "digest": digest[:]}, "signature": sig}}
	return json.Marshal(bundle)
}

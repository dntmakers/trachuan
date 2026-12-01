package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

type correctionRequest struct {
	SchemaVersion       int    `json:"schema_version"`
	Code                string `json:"code"`
	Version             string `json:"version"`
	Operation           string `json:"operation"`
	InputManifestSHA256 string `json:"input_manifest_sha256"`
}

func readCorrectionRequest(work, id, code, version string) (correctionRequest, error) {
	return readHandoffRequest(work, id, code, version, "correction")
}

func readHandoffRequest(work, id, code, version, operation string) (correctionRequest, error) {
	var request correctionRequest
	if !validHex(id, 32) {
		return request, errors.New("invalid handoff ID")
	}
	path := filepath.Join(work, "ocr", "handoff")
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return request, err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, id+".json", 1024*1024)
	if err != nil {
		return request, err
	}
	if json.Unmarshal(data, &request) != nil {
		return correctionRequest{}, errors.New("invalid handoff request")
	}
	canonical, err := json.Marshal(request)
	if err != nil || !bytes.Equal(data, canonical) || request.SchemaVersion != 1 || request.Code != code || request.Version != version || request.Operation != operation || !validHex(request.InputManifestSHA256, 64) {
		return correctionRequest{}, errors.New("invalid handoff request")
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return correctionRequest{}, err
	}
	return request, nil
}

package ocr

import (
	"errors"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
	"gopkg.in/yaml.v3"
)

type parserApproval struct {
	Code        string `yaml:"code"`
	Version     string `yaml:"version"`
	PDFSHA256   string `yaml:"pdf_sha256"`
	PagesSHA256 string `yaml:"pages_sha256"`
}

type approvalFile struct {
	SchemaVersion int              `yaml:"schema_version"`
	Approvals     []parserApproval `yaml:"approvals"`
}

func parseApprovals(data []byte, reg *registry.Registry) (map[EditionKey]parserApproval, error) {
	var result approvalFile
	err := decodeClosedYAML(data, build.MaxOCRApprovalBytes, "approval", &result, func(root *yaml.Node) error {
		if err := waiverMapping(root, map[string]string{"schema_version": "!!int", "approvals": "!!seq"}); err != nil {
			return err
		}
		for _, entry := range waiverField(root, "approvals").Content {
			if err := waiverMapping(entry, map[string]string{"code": "!!str", "version": "!!str", "pdf_sha256": "!!str", "pages_sha256": "!!str"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result.SchemaVersion != 1 || reg == nil {
		return nil, errors.New("invalid approval version or registry")
	}
	keys := make([]EditionKey, len(result.Approvals))
	approvals := make(map[EditionKey]parserApproval, len(result.Approvals))
	for i, a := range result.Approvals {
		if !validHex(a.PDFSHA256, 64) || !validHex(a.PagesSHA256, 64) {
			return nil, errors.New("invalid approval edition")
		}
		keys[i] = EditionKey{Code: a.Code, Version: a.Version}
		approvals[keys[i]] = a
	}
	if !registeredUnique(reg, keys) {
		return nil, errors.New("invalid approval edition")
	}
	return approvals, nil
}

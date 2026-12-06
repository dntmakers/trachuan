package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func committedAppendixEvidence(ctx context.Context, snapshot stage.Snapshot, key, dir, manifest, fetchDir, fetchHash string, document *Document) ([]verifiedAppendixEvidence, error) {
	registrations, err := source.ParseDOCXAppendices([]byte(snapshot.DOCXAppendices.RegistryYAML))
	if err != nil {
		return nil, fmt.Errorf("parse component registry: %w", err)
	}
	var relevant []source.DOCXAppendix
	for _, registration := range registrations {
		if registration.Key == key {
			relevant = append(relevant, registration)
		}
	}
	if len(relevant) == 0 {
		return nil, nil
	}
	bodyListed, _, bodyBytes, err := artifact.ReadVerifiedMemberBounded(ctx, dir, "body.json", manifest, -1, ComponentMemberLimit)
	if err != nil {
		return nil, fmt.Errorf("verify component body: %w", err)
	}
	if !bodyListed {
		return nil, fmt.Errorf("missing component body")
	}
	textListed, _, textBytes, err := artifact.ReadVerifiedMemberBounded(ctx, dir, "text.json", manifest, -1, ComponentMemberLimit)
	if err != nil {
		return nil, fmt.Errorf("verify component text: %w", err)
	}
	if !textListed {
		return nil, fmt.Errorf("missing component text")
	}
	var fields struct {
		Selected   string `json:"selected_text_source"`
		Components struct {
			Body struct {
				TextSource string `json:"text_source"`
			} `json:"body"`
		} `json:"components"`
	}
	if err = json.Unmarshal(textBytes, &fields); err != nil {
		return nil, fmt.Errorf("decode component text: %w", err)
	}
	selected := fields.Components.Body.TextSource
	if snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
		selected = fields.Selected
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(bodyBytes))
	body, err := decodeComponentBody(bodyBytes, key, snapshot.DOCXAppendices.BodyRecipeSHA256, digest, selected)
	if err != nil {
		return nil, err
	}
	rootOrdinal, rootErr := appendixOrdinalStart(body.Provisions)
	manifestLimit := int64(-1)
	if snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
		manifestLimit = ComponentFetchManifestLimit
	}
	var proofs []verifiedAppendixEvidence
	for _, registration := range relevant {
		if len(body.Provisions) == 0 || document.Number != registration.Number || body.RecipeSHA256 != registration.BodyRecipeSHA256 || digest != registration.BodyExtractSHA256 {
			continue
		}
		listed := false
		for _, file := range document.Files {
			if file.SHA256 == registration.FileSHA256 {
				listed = true
			}
		}
		if !listed {
			continue
		}
		ordinal := rootOrdinal
		if rootErr != nil {
			ordinal = 1
		}
		proof, err := parseAppendixEvidence(ctx, fetchDir, fetchHash, registration, snapshot.DOCXAppendices.ParserRecipeSHA256, ordinal, manifestLimit)
		if err != nil {
			return nil, err
		}
		if proof.State == "served" {
			if rootErr != nil {
				return nil, rootErr
			}
			if rootOrdinal == 2147483647 {
				rootErr = fmt.Errorf("appendix root ordinal overflow")
			} else {
				rootOrdinal++
			}
		}
		proofs = append(proofs, proof)
	}
	return proofs, nil
}

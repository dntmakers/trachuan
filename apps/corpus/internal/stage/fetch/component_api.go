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

type VerifiedComponentSelection struct {
	Source, InputHash, FileName, FileSHA256, Gap, BodyInputsSHA256 string
	Detector                                                       DetectorInputsV1
}

type ComponentAdmissionRequest struct {
	Dir, ManifestSHA256, Key, ItemRecipe, InputHash string
	Snapshot                                        stage.Snapshot
	Document                                        *Document
	FetchSHA256                                     string
	FetchDir                                        string
	Selection                                       *VerifiedComponentSelection
	EmptyProof                                      *ComponentEmptyProof
	InventoryAbsent                                 bool
}

func VerifyComponentArtifact(ctx context.Context, request ComponentAdmissionRequest) error {
	contract, err := stage.ExtractContract(request.Snapshot, request.ItemRecipe)
	if err != nil || (contract != stage.ExtractRecordComponents && contract != "docx-appendices/2") {
		return fmt.Errorf("invalid component snapshot")
	}
	data, err := json.Marshal(request.Snapshot)
	if err != nil {
		return fmt.Errorf("encode frozen snapshot: %w", err)
	}
	entries, err := source.ParseDOCXAppendices([]byte(request.Snapshot.DOCXAppendices.RegistryYAML))
	if err != nil {
		return err
	}
	var relevant []source.DOCXAppendix
	for _, entry := range entries {
		if entry.Key == request.Key {
			relevant = append(relevant, entry)
		}
	}
	internal := componentAdmissionRequest{dir: request.Dir, manifestHash: request.ManifestSHA256, key: request.Key, snapshot: string(data), itemRecipe: request.ItemRecipe, inputHash: request.InputHash, document: request.Document, fetchHash: request.FetchSHA256, fetchDir: request.FetchDir, ctx: ctx, emptyProof: request.EmptyProof}
	if request.Selection != nil {
		s := request.Selection
		internal.selection = &verifiedComponentSelection{Source: s.Source, InputHash: s.InputHash, FileName: s.FileName, FileSHA256: s.FileSHA256, Gap: s.Gap, Detector: s.Detector, BodyInputsSHA256: s.BodyInputsSHA256}
	}
	if request.InventoryAbsent {
		internal.absence = &verifiedFetchAbsence{Key: request.Key}
	} else if len(relevant) != 0 {
		if request.Document == nil || request.Selection == nil {
			return fmt.Errorf("verified fetch input required")
		}
		listed, _, bodyBytes, readErr := artifact.ReadVerifiedMemberBounded(ctx, request.Dir, "body.json", request.ManifestSHA256, -1, ComponentMemberLimit)
		if readErr != nil {
			return fmt.Errorf("verify body member: %w", readErr)
		}
		if !listed {
			return fmt.Errorf("missing body member")
		}
		bodyHash := fmt.Sprintf("%x", sha256.Sum256(bodyBytes))
		body, bodyErr := decodeComponentBody(bodyBytes, request.Key, request.Snapshot.DOCXAppendices.BodyRecipeSHA256, bodyHash, request.Selection.Source)
		if bodyErr != nil {
			return bodyErr
		}
		rootOrdinal, rootErr := appendixOrdinalStart(body.Provisions)
		for _, registration := range relevant {
			if len(body.Provisions) == 0 || request.Document.Number != registration.Number || body.RecipeSHA256 != registration.BodyRecipeSHA256 || bodyHash != registration.BodyExtractSHA256 {
				continue
			}
			listed := false
			for _, file := range request.Document.Files {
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
			manifestLimit := int64(-1)
			if contract == "docx-appendices/2" {
				manifestLimit = ComponentFetchManifestLimit
			}
			proof, parseErr := parseAppendixEvidence(ctx, request.FetchDir, request.FetchSHA256, registration, request.Snapshot.DOCXAppendices.ParserRecipeSHA256, ordinal, manifestLimit)
			if parseErr != nil {
				return parseErr
			}
			if proof.State == "served" {
				if rootErr != nil {
					return rootErr
				}
				if rootOrdinal == 2147483647 {
					rootErr = fmt.Errorf("appendix root ordinal overflow")
				} else {
					rootOrdinal++
				}
			}
			internal.appendixEvidence = append(internal.appendixEvidence, proof)
		}
	}
	_, err = admitComponent(internal)
	return err
}

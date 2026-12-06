package fetch

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

type VerifiedComponentSelection struct {
	Source, InputHash, FileName, FileSHA256, Gap string
	Detector                                     DetectorInputsV1
}

type ComponentAdmissionRequest struct {
	Dir, ManifestSHA256, Key, ItemRecipe, InputHash string
	Snapshot                                        stage.Snapshot
	Document                                        *Document
	FetchSHA256                                     string
	Selection                                       *VerifiedComponentSelection
	InventoryAbsent                                 bool
}

func VerifyComponentArtifact(request ComponentAdmissionRequest) error {
	contract, err := stage.ExtractContract(request.Snapshot, request.ItemRecipe)
	if err != nil || contract != stage.ExtractRecordComponents {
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
	if !request.InventoryAbsent {
		for _, entry := range entries {
			if entry.Key == request.Key {
				return fmt.Errorf("registered appendix evidence not wired")
			}
		}
	}
	internal := componentAdmissionRequest{dir: request.Dir, manifestHash: request.ManifestSHA256, key: request.Key, snapshot: string(data), itemRecipe: request.ItemRecipe, inputHash: request.InputHash, document: request.Document, fetchHash: request.FetchSHA256}
	if request.Selection != nil {
		s := request.Selection
		internal.selection = &verifiedComponentSelection{Source: s.Source, InputHash: s.InputHash, FileName: s.FileName, FileSHA256: s.FileSHA256, Gap: s.Gap, Detector: s.Detector}
	}
	if request.InventoryAbsent {
		internal.absence = &verifiedFetchAbsence{Key: request.Key}
	}
	_, err = admitComponent(internal)
	return err
}

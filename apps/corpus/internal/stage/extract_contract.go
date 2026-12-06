package stage

import (
	"encoding/hex"
	"fmt"
	"strings"
)

func ExtractContract(snapshot Snapshot, verifiedRecipe string) (string, error) {
	switch snapshot.ExtractRecordContract {
	case ExtractRecordLegacy, ExtractRecordV1:
		if snapshot.DOCXAppendices != nil {
			return "", fmt.Errorf("unexpected component declaration")
		}
	case ExtractRecordComponents, ExtractRecordComponentsV2:
		if err := ValidateComponentDeclaration(snapshot.DOCXAppendices); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("missing or unknown extract record contract")
	}
	if !validExtractDigest(verifiedRecipe) {
		return "", fmt.Errorf("invalid extract recipe hash")
	}
	if snapshot.Recipes["extract"] != verifiedRecipe {
		return "", fmt.Errorf("extract recipe does not match frozen snapshot")
	}
	return snapshot.ExtractRecordContract, nil
}

func validExtractDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

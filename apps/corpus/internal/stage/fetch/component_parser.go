package fetch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/source"
)

type VerifiedAppendix struct {
	State    string
	Units    []docx.Unit
	Complete bool
}

func ReadVerifiedAppendix(ctx context.Context, fetchDir, fetchHash string, registration source.DOCXAppendix, parserRecipe string, manifestLimit ...int64) (VerifiedAppendix, error) {
	var proof VerifiedAppendix
	if parserRecipe != docx.ParserRecipeSHA256 {
		return proof, fmt.Errorf("unknown DOCX parser recipe")
	}
	if err := ctx.Err(); err != nil {
		return proof, err
	}
	limit := int64(-1)
	if len(manifestLimit) > 1 {
		return proof, fmt.Errorf("multiple manifest limits")
	}
	if len(manifestLimit) == 1 {
		limit = manifestLimit[0]
	}
	var data []byte
	listed, digest, err := artifact.StreamVerifiedMemberExtent(ctx, fetchDir, filepath.Join("files", registration.FileSHA256), fetchHash, limit, func(reader io.Reader) error {
		var readErr error
		data, readErr = io.ReadAll(io.LimitReader(reader, 50_000_001))
		return readErr
	})
	if err != nil {
		return proof, fmt.Errorf("verify appendix bytes: %w", err)
	}
	if !listed || digest != registration.FileSHA256 {
		return proof, fmt.Errorf("missing verified appendix member")
	}
	if err = ctx.Err(); err != nil {
		return proof, err
	}
	proof = VerifiedAppendix{}
	if len(data) > 50_000_000 {
		proof.State = "unreadable"
		return proof, nil
	}
	units, err := docx.ReadAppendix(ctx, bytes.NewReader(data), int64(len(data)), registration.ID, registration.Title, registration.FileSHA256)
	if err != nil {
		if ctx.Err() != nil {
			return VerifiedAppendix{}, ctx.Err()
		}
		proof.State = "unreadable"
		return proof, nil
	}
	proof.Units = units
	proof.State = "served"
	proof.Complete = appendixTextComplete(units)
	return proof, nil
}

func parseAppendixEvidence(ctx context.Context, fetchDir, fetchHash string, registration source.DOCXAppendix, parserRecipe string, rootOrdinal int, manifestLimit ...int64) (verifiedAppendixEvidence, error) {
	parsed, err := ReadVerifiedAppendix(ctx, fetchDir, fetchHash, registration, parserRecipe, manifestLimit...)
	if err != nil {
		return verifiedAppendixEvidence{}, err
	}
	proof := verifiedAppendixEvidence{Key: registration.Key, ID: registration.ID, FileSHA256: registration.FileSHA256, ParserRecipe: parserRecipe, State: parsed.State, Complete: parsed.Complete}
	if parsed.State == "served" {
		proof.Units, err = appendixUnitsForProof(parsed.Units, rootOrdinal)
		if err != nil {
			return verifiedAppendixEvidence{}, err
		}
	}
	return proof, nil
}

func appendixTextComplete(units []docx.Unit) bool {
	var paragraphChars, tableChars int64
	for i, unit := range units {
		if i == 0 {
			continue
		}
		if unit.Cells == nil {
			paragraphChars += int64(utf8.RuneCountInString(unit.Text))
		} else {
			for _, cell := range unit.Cells {
				tableChars += int64(utf8.RuneCountInString(strings.ReplaceAll(cell, "\n", "")))
			}
		}
	}
	return 10*tableChars <= paragraphChars+tableChars
}

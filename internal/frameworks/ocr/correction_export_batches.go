package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
)

const maxCheckEvidenceBytes = 16 * 1024 * 1024
const minSourceFindingBytes = len(`{"page":1,"kind":"","ocr":"","pdf":"","note":"","affects_structure":""}`)
const addedFindingDigestBytes = len(`"finding_sha256":"` + "0000000000000000000000000000000000000000000000000000000000000000" + `",`)
const maxCorrectionFindingsBytes = maxCheckEvidenceBytes + (maxCheckEvidenceBytes/minSourceFindingBytes+1)*addedFindingDigestBytes + 2

type correctionFinding struct {
	FindingSHA256    string `json:"finding_sha256"`
	Page             int    `json:"page"`
	Kind             string `json:"kind"`
	OCR              string `json:"ocr"`
	PDF              string `json:"pdf"`
	Note             string `json:"note"`
	AffectsStructure string `json:"affects_structure"`
}
type correctionBatch struct {
	Batch    int              `json:"batch"`
	Pages    []agentBatchPage `json:"pages"`
	Findings fileReference    `json:"findings"`
}
type correctionBatches struct {
	SchemaVersion             int               `json:"schema_version"`
	RunID                     string            `json:"run_id"`
	Code                      string            `json:"code"`
	Version                   string            `json:"version"`
	PDFSHA256                 string            `json:"pdf_sha256"`
	VisionManifestSHA256      string            `json:"vision_manifest_sha256"`
	SourceCheckManifestSHA256 string            `json:"source_check_manifest_sha256"`
	InputSHA256               string            `json:"input_sha256"`
	RecipeSHA256              string            `json:"recipe_sha256"`
	TermsID                   string            `json:"terms_id"`
	TermsSHA256               string            `json:"terms_sha256"`
	Batches                   []correctionBatch `json:"batches"`
}

func encodeCorrectionBatches(run string, bundle bundleContents, source, recipe, terms, termsDigest string, findings []checkFinding) ([]byte, map[int][]byte, error) {
	if !validHex(run, 32) || !validHex(source, 64) || !validHex(recipe, 64) || !validHex(termsDigest, 64) || !validHex(bundle.InputSHA256, 64) || !validHex(bundle.Vision.PDFSHA256, 64) || terms == "" || bundle.Vision.Code == "" || bundle.Vision.Version == "" || len(bundle.Pages) == 0 || len(bundle.Pages) > maxPages || len(bundle.Pages) != len(bundle.Vision.Images) || len(findings) == 0 {
		return nil, nil, errors.New("invalid correction batch input")
	}
	byPage := make(map[int][]checkFinding)
	for _, f := range findings {
		if f.Page < 1 || f.Page > len(bundle.Pages) {
			return nil, nil, errors.New("invalid finding page")
		}
		byPage[f.Page] = append(byPage[f.Page], f)
	}
	out := correctionBatches{SchemaVersion: 2, RunID: run, Code: bundle.Vision.Code, Version: bundle.Vision.Version, PDFSHA256: bundle.Vision.PDFSHA256, VisionManifestSHA256: hashLine(bundle.Manifest), SourceCheckManifestSHA256: source, InputSHA256: bundle.InputSHA256, RecipeSHA256: recipe, TermsID: terms, TermsSHA256: termsDigest}
	result := map[int][]byte{}
	var current []correctionFinding
	flush := func() error {
		if len(out.Batches) == 0 {
			return nil
		}
		sort.Slice(current, func(i, j int) bool {
			if current[i].Page != current[j].Page {
				return current[i].Page < current[j].Page
			}
			return current[i].FindingSHA256 < current[j].FindingSHA256
		})
		var encoded bytes.Buffer
		encoded.WriteByte('[')
		for i, finding := range current {
			row, err := json.Marshal(finding)
			if err != nil {
				return err
			}
			if encoded.Len()+len(row)+2 > maxCorrectionFindingsBytes {
				return errors.New("correction findings exceed size limit")
			}
			if i > 0 {
				encoded.WriteByte(',')
			}
			encoded.Write(row)
		}
		encoded.WriteByte(']')
		data := encoded.Bytes()
		n := len(out.Batches)
		result[n] = data
		out.Batches[n-1].Findings = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
		current = nil
		return nil
	}
	selected := 0
	for i, p := range bundle.Pages {
		if p.Page != i+1 {
			return nil, nil, errors.New("invalid page order")
		}
		fs := byPage[i+1]
		if len(fs) == 0 {
			continue
		}
		if selected%8 == 0 {
			if err := flush(); err != nil {
				return nil, nil, err
			}
			out.Batches = append(out.Batches, correctionBatch{Batch: len(out.Batches) + 1, Pages: []agentBatchPage{}})
		}
		n := len(out.Batches) - 1
		local := len(out.Batches[n].Pages) + 1
		out.Batches[n].Pages = append(out.Batches[n].Pages, agentBatchPage{PhysicalPage: i + 1, Image: bundle.Vision.Images[i], Text: fileReference{SHA256: hashLine([]byte(p.Text)), Size: int64(len(p.Text))}})
		for _, f := range fs {
			digest, err := findingDigest(f)
			if err != nil {
				return nil, nil, err
			}
			current = append(current, correctionFinding{digest, local, f.Kind, f.OCR, f.PDF, f.Note, f.AffectsStructure})
		}
		selected++
	}
	if err := flush(); err != nil {
		return nil, nil, err
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxBundleBatchesBytes {
		return nil, nil, errors.New("correction batches exceed size limit")
	}
	return data, result, nil
}

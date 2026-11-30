package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

func recomputeAgentEvidence(run string, vision bundleContents, terms string, batches []byte, replies [][]byte, receipts []agentReceipt, start, end time.Time) (agentEvidence, []byte, error) {
	var empty agentEvidence
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		return empty, nil, err
	}
	expected, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
	if err != nil || !bytes.Equal(expected, batches) {
		return empty, nil, errors.New("agent batches mismatch")
	}
	var receiptLines []byte
	for _, receipt := range receipts {
		raw, e := json.Marshal(receipt)
		if e != nil {
			return empty, nil, e
		}
		receiptLines = append(receiptLines, raw...)
		receiptLines = append(receiptLines, '\n')
	}
	ordered, model, err := validateAgentReceipts(receiptLines, replies, start, end)
	if err != nil {
		return empty, nil, err
	}
	key, err := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: terms, ModelID: model}).digest()
	if err != nil {
		return empty, nil, err
	}
	var parsed agentBatches
	if json.Unmarshal(batches, &parsed) != nil {
		return empty, nil, errors.New("invalid agent batches")
	}
	pages := make([]Page, len(vision.Pages))
	for i, page := range vision.Pages {
		pages[i] = Page{Text: page.Text}
	}
	result, err := mergeAgentReplies(parsed.Batches, replies, pages)
	if err != nil {
		return empty, nil, err
	}
	refs := make([]fileReference, len(replies))
	for i, reply := range replies {
		refs[i] = fileReference{SHA256: hashLine(reply), Size: int64(len(reply))}
	}
	evidence := agentEvidence{SchemaVersion: 1, RunID: run, CheckKey: key, InputSHA256: vision.InputSHA256, ModelID: model, BatchesSHA256: hashLine(batches), Receipts: ordered, Replies: refs, Result: result}
	raw, err := encodeAgentEvidence(evidence)
	return evidence, raw, err
}

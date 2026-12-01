package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

type readingCheck struct {
	reading      checkerReading
	recipeDigest string
	termsID      string
	terms        string
}

func visionReadingCheck(visionKey string, vision bundleContents, terms string) (readingCheck, error) {
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		return readingCheck{}, err
	}
	return readingCheck{reading: visionCheckerReading(visionKey, vision), recipeDigest: recipe, termsID: agentTermsID, terms: terms}, nil
}

func recomputeAgentEvidence(run string, vision bundleContents, terms string, batches []byte, replies [][]byte, receipts []agentReceipt, start, end time.Time) (agentEvidence, []byte, error) {
	check, err := visionReadingCheck("", vision, terms)
	if err != nil {
		return agentEvidence{}, nil, err
	}
	lines, err := correctionReceiptLines(receipts)
	if err != nil {
		return agentEvidence{}, nil, err
	}
	return computeReadingEvidence(run, check, batches, replies, lines, start, end, nil, nil)
}

func computeReadingEvidence(run string, check readingCheck, batches []byte, replies [][]byte, receipts []byte, start, end time.Time, prior error, verified func()) (agentEvidence, []byte, error) {
	var empty agentEvidence
	expected, _, err := encodeReadingBatches(run, check.reading, check.recipeDigest, check.termsID, check.terms)
	if err != nil || !bytes.Equal(expected, batches) {
		return empty, nil, errors.New("agent batches mismatch")
	}
	var parsed agentBatches
	if json.Unmarshal(batches, &parsed) != nil || len(parsed.Batches) != len(replies) {
		return empty, nil, errors.New("invalid agent batches")
	}
	ordered, model, receiptErr := validateAgentReceipts(receipts, replies, start, end)
	payloads, payloadErr := agentReplyPayloads(run, check.reading.operation, batches, replies)
	result, replyErr := mergeAgentReplies(parsed.Batches, payloads, check.reading.checkPages())
	if err = errors.Join(prior, receiptErr, payloadErr, replyErr); err != nil {
		return empty, nil, err
	}
	if verified != nil {
		verified()
	}
	key, err := readingCheckerKey(check.reading, check.recipeDigest, check.terms, model).digest()
	if err != nil {
		return empty, nil, err
	}
	refs := make([]fileReference, len(replies))
	for i, reply := range replies {
		refs[i] = fileReference{SHA256: hashLine(reply), Size: int64(len(reply))}
	}
	version := 1
	if check.reading.operation == "corrected_check" {
		version = 2
	}
	evidence := agentEvidence{SchemaVersion: version, RunID: run, CheckKey: key, InputSHA256: check.reading.input, ModelID: model, BatchesSHA256: hashLine(batches), Receipts: ordered, Replies: refs, Result: result}
	raw, err := encodeAgentEvidence(evidence)
	return evidence, raw, err
}

func agentReplyPayloads(run, operation string, batches []byte, replies [][]byte) ([][]byte, error) {
	if operation == "vision_check" {
		return replies, nil
	}
	if operation != "corrected_check" {
		return nil, errors.New("invalid agent operation")
	}
	payloads := make([][]byte, len(replies))
	var failures []error
	for i, reply := range replies {
		binding, err := encodeReplyBinding(run, operation, batches, i+1)
		if err != nil {
			return nil, err
		}
		payload, err := decodeBoundReply(reply, binding, "result")
		if err != nil {
			failures = append(failures, &AgentBatchError{Batch: i + 1, Err: err})
			continue
		}
		payloads[i] = payload
	}
	return payloads, errors.Join(failures...)
}

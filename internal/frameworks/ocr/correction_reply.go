package ocr

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

const maxCorrectionReplyBytes = 262144

func decodeBoundReply(raw, binding []byte, payload string) (json.RawMessage, error) {
	invalid := errors.New("invalid bound reply")
	var expected replyBinding
	if json.Unmarshal(binding, &expected) != nil || len(raw) == 0 || len(raw) > maxCorrectionReplyBytes || !validJSONUnicode(raw) {
		return nil, invalid
	}
	if _, err := steprecipe.CanonicalJSON(raw); err != nil {
		return nil, invalid
	}
	fields, err := exactCheckObject(raw, "binding", payload)
	if err != nil {
		return nil, invalid
	}
	echo, err := exactCheckObject(fields["binding"], "run_id", "operation", "batch_input_sha256")
	if err != nil {
		return nil, invalid
	}
	run, e1 := readCheckValue[string](echo["run_id"])
	operation, e2 := readCheckValue[string](echo["operation"])
	input, e3 := readCheckValue[string](echo["batch_input_sha256"])
	if e1 != nil || e2 != nil || e3 != nil || run != expected.RunID || operation != expected.Operation || input != expected.BatchInputSHA256 {
		return nil, invalid
	}
	return fields[payload], nil
}

func decodeCorrectionReply(raw, binding []byte, pages int) ([]correctionEdit, error) {
	invalid := func() ([]correctionEdit, error) { return nil, errors.New("invalid correction reply") }
	if pages < 1 || pages > 8 {
		return invalid()
	}
	payload, err := decodeBoundReply(raw, binding, "edits")
	if err != nil {
		return invalid()
	}
	items, err := checkArray(payload)
	if err != nil || len(items) > pages*64 {
		return invalid()
	}
	perPage := make([]int, pages)
	edits := make([]correctionEdit, 0, len(items))
	for _, item := range items {
		m, e := exactCheckObject(item, "page", "finding_sha256", "before", "after", "anchor_side", "anchor")
		if e != nil {
			return invalid()
		}
		page, e1 := readCheckValue[int](m["page"])
		digest, e2 := readCheckValue[string](m["finding_sha256"])
		before, e3 := readCheckValue[string](m["before"])
		after, e4 := readCheckValue[string](m["after"])
		side, e5 := readCheckValue[string](m["anchor_side"])
		anchor, e6 := readCheckValue[string](m["anchor"])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || e6 != nil || page < 1 || page > pages || !validHex(digest, 64) || (side != "none" && side != "before" && side != "after") {
			return invalid()
		}
		for _, s := range []string{before, after, anchor} {
			if len(s) > 4096 || !validCheckString(s) {
				return invalid()
			}
		}
		perPage[page-1]++
		if perPage[page-1] > 64 {
			return invalid()
		}
		edits = append(edits, correctionEdit{Page: page, FindingSHA256: digest, Before: before, After: after, AnchorSide: side, Anchor: anchor})
	}
	return edits, nil
}

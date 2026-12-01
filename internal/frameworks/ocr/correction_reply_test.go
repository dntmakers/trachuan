package ocr

import (
	"strings"
	"testing"
)

func TestCorrectionReply_Decode(t *testing.T) {
	run, batches := strings.Repeat("a", 32), []byte(`{"synthetic":true}`)
	binding, err := encodeCorrectionBinding(run, batches, 1)
	if err != nil {
		t.Fatal(err)
	}
	other, err := encodeCorrectionBinding(run, batches, 2)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("b", 64)
	edit := `{"page":2,"finding_sha256":"` + digest + `","before":"7","after":"8","anchor_side":"none","anchor":""}`
	valid := `{"binding":` + string(binding) + `,"edits":[` + edit + `]}`
	edits, err := decodeCorrectionReply([]byte(valid), binding, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(edits) != 1 || edits[0] != (correctionEdit{Page: 2, FindingSHA256: digest, Before: "7", After: "8", AnchorSide: "none"}) {
		t.Fatalf("unexpected edits: %+v", edits)
	}
	empty, err := decodeCorrectionReply([]byte(`{"binding":`+string(binding)+`,"edits":[]}`), binding, 2)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty edits: %+v %v", empty, err)
	}
	spaced := ` {"edits":[` + edit + `], "binding":` + string(binding) + `}`
	if _, err = decodeCorrectionReply([]byte(spaced), binding, 2); err != nil {
		t.Fatalf("rejected noncanonical but closed JSON: %v", err)
	}
	swapRun := strings.Replace(string(binding), run, strings.Repeat("c", 32), 1)
	swapOperation := strings.Replace(string(binding), `"correction"`, `"corrected_check"`, 1)
	long := strings.Repeat("x", 4097)
	pageEdits := make([]string, 0, 65)
	for range 65 {
		pageEdits = append(pageEdits, edit)
	}
	for name, raw := range map[string]string{
		"empty":                ``,
		"other batch":          `{"binding":` + string(other) + `,"edits":[]}`,
		"other run":            `{"binding":` + swapRun + `,"edits":[]}`,
		"other operation":      `{"binding":` + swapOperation + `,"edits":[]}`,
		"missing binding":      `{"edits":[]}`,
		"null binding":         `{"binding":null,"edits":[]}`,
		"binding extra":        `{"binding":` + strings.Replace(string(binding), `{`, `{"extra":1,`, 1) + `,"edits":[]}`,
		"null edits":           `{"binding":` + string(binding) + `,"edits":null}`,
		"unknown field":        `{"binding":` + string(binding) + `,"edits":[],"note":""}`,
		"duplicate field":      `{"binding":` + string(binding) + `,"edits":[],"edits":[]}`,
		"duplicate edit field": `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"before":"7"`, `"before":"7","before":"7"`, 1) + `]}`,
		"null string":          `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"after":"8"`, `"after":null`, 1) + `]}`,
		"missing anchor":       `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `,"anchor":""`, ``, 1) + `]}`,
		"NUL":                  `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"after":"8"`, `"after":"8\u0000"`, 1) + `]}`,
		"lone surrogate":       `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"after":"8"`, `"after":"\ud800"`, 1) + `]}`,
		"page zero":            `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"page":2`, `"page":0`, 1) + `]}`,
		"page beyond batch":    `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"page":2`, `"page":3`, 1) + `]}`,
		"fractional page":      `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"page":2`, `"page":2.0`, 1) + `]}`,
		"bad digest":           `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, digest, "B"+digest[1:], 1) + `]}`,
		"bad side":             `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"none"`, `"left"`, 1) + `]}`,
		"long after":           `{"binding":` + string(binding) + `,"edits":[` + strings.Replace(edit, `"after":"8"`, `"after":"`+long+`"`, 1) + `]}`,
		"too many on a page":   `{"binding":` + string(binding) + `,"edits":[` + strings.Join(pageEdits, ",") + `]}`,
		"oversized":            `{"binding":` + string(binding) + `,"edits":[],"pad":"` + strings.Repeat("x", 262144) + `"}`,
		"trailing value":       `{"binding":` + string(binding) + `,"edits":[]}{}`,
	} {
		if _, err = decodeCorrectionReply([]byte(raw), binding, 2); err == nil {
			t.Errorf("%s: accepted invalid reply", name)
		}
	}
}

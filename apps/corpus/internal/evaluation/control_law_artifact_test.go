package evaluation

import (
	"strings"
	"testing"
)

const controlLawArtifact = `- id: law-link
  kind: control_law_link
  target: {key: "vn:vbpl:1", anchor: "dieu-1"}
  claim: {control: {code: nist, version: "1", citation: AC-1}, relation_kind: related}
  evidence: {quote: "exact law provision text"}
  depends:
    contract: 1
    target: {number_norm: "1", text_source: source_tree, text_sha256: "sha256:1111111111111111111111111111111111111111111111111111111111111111", heading_sha256: "sha256:2222222222222222222222222222222222222222222222222222222222222222", ancestors: []}
    target_own_sha256: "sha256:3333333333333333333333333333333333333333333333333333333333333333"
    control_sha256: "sha256:4444444444444444444444444444444444444444444444444444444444444444"
  reviewed: {date: "2099-11-18", by: owner, method: human}
`

func TestControlLawArtifact_WarningBindings(t *testing.T) {
	caseRow := WarningCase{EntryID: "effect-example", Target: "vn:vbpl:1#dieu-5", Acting: "vn:vbpl:2#dieu-30/khoan-2", RelationKind: "repeals"}
	source := append(warningKnowledge(), []byte(controlLawArtifact)...)
	report := []byte(`[{"id":"effect-example","kind":"provision_effect","target_key":"vn:vbpl:1","outcome":"applied"}]`)
	got, err := BindWarningCases([]WarningCase{caseRow}, "vn", source, report)
	if err != nil || len(got) != 1 || got[0].Outcome != "applied" {
		t.Fatalf("got = %+v, err = %v", got, err)
	}
	caseRow.EntryID = "law-link"
	_, err = BindWarningCases([]WarningCase{caseRow}, "vn", source, report)
	if err == nil || !strings.Contains(err.Error(), `warning entry "law-link" has wrong kind`) {
		t.Fatalf("wrong kind error = %v", err)
	}
}

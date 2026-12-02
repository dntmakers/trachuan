package evidence

import (
	"bytes"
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

func TestControlLawArtifact_IgnoredByLaw(t *testing.T) {
	got, err := reviewDecisions("vn", []byte(controlLawArtifact))
	if err != nil || len(got) != 0 {
		t.Fatalf("got = %+v, err = %v", got, err)
	}
}

func TestControlLawArtifact_LeavesFindingsUnchanged(t *testing.T) {
	decision := `- id: decision-one
  kind: review_decision
  target: {finding: "sha256:1111111111111111111111111111111111111111111111111111111111111111"}
  claim: {reason_code: expected, reason: "Reviewed."}
  depends: {fingerprint: "sha256:2222222222222222222222222222222222222222222222222222222222222222", semantics: 1, first_rel: "20991118_1"}
  reviewed: {date: "2099-11-18", by: owner, method: human}
`
	before := strings.Replace(controlLawArtifact, "law-link", "aaa-link", 1)
	after := strings.Replace(controlLawArtifact, "law-link", "zzz-link", 1)
	var baseline []byte
	for _, source := range []string{decision, before + decision, decision + after} {
		decisions, err := reviewDecisions("vn", []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		if len(decisions) != 1 || decisions[0].ID != "decision-one" || decisions[0].Key != "sha256:"+strings.Repeat("1", 64) || decisions[0].Fingerprint != "sha256:"+strings.Repeat("2", 64) || decisions[0].Semantics != 1 || decisions[0].FirstRel != "20991118_1" {
			t.Fatalf("decisions = %+v", decisions)
		}
		file, err := compute(computeInput{Rel: "20991118_1", Decisions: decisions})
		if err != nil {
			t.Fatal(err)
		}
		data, err := file.encode()
		if err != nil {
			t.Fatal(err)
		}
		if baseline == nil {
			baseline = data
			continue
		}
		if !bytes.Equal(data, baseline) {
			t.Fatalf("findings differ: %s != %s", data, baseline)
		}
	}
}

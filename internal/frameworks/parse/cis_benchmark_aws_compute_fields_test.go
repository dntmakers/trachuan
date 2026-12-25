package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_AWSComputeFields(t *testing.T) {
	const label = "References:"
	required := map[string][]string{"1.2": {label}}
	pin := cisAWSComputeFieldHash(required)
	for _, tc := range []struct {
		name, pin, fails string
		omitted          map[string][]string
	}{
		{"pinned omission", pin, "", required},
		{"unpinned omission", "", "unexpected benchmark field", required},
		{"edition pin", cisAWSCompute201().text.fieldSHA, cisFieldPinError, required},
		{"moved to the next recommendation", pin, cisFieldPinError, map[string][]string{"1.3": {label}}},
		{"another label omitted instead", pin, cisFieldPinError, map[string][]string{"1.2": {"Rationale:"}}},
		{"extra omission", pin, cisFieldPinError, map[string][]string{"1.2": {label}, "2.2": {label}}},
		{"extra omission in the same recommendation", pin, cisFieldPinError, map[string][]string{"1.2": {"Remediation:", label}}},
		{"optional label lost", pin, cisFieldPinError, map[string][]string{"1.2": {label}, "1.1": {"Impact:"}}},
		{"label reappears", pin, cisFieldPinError, nil},
		{"pin without an omission", cisAWSComputeFieldHash(nil), cisFieldPinError, nil},
		{"optional omission is no witness", cisAWSComputeFieldHash(map[string][]string{"1.1": {"Impact:"}}), cisFieldPinError, map[string][]string{"1.1": {"Impact:"}}},
		{"several omissions", cisAWSComputeFieldHash(map[string][]string{"1.1": {"Rationale:"}, "2.2": {"Remediation:", label}}), "", map[string][]string{"1.1": {"Rationale:"}, "2.2": {"Remediation:", label}}},
		{"first label omitted", cisAWSComputeFieldHash(map[string][]string{"1.2": {"Profile Applicability:"}}), "missing benchmark profile", map[string][]string{"1.2": {"Profile Applicability:"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisAWSComputeFixture(tc.omitted, nil)
			p.text.fieldSHA = tc.pin
			nodes, err := cisBenchmarkPagesResolved(in, cisAWSCompute201SHA, p)
			if tc.fails != "" {
				if err == nil || nodes != nil || err.Error() != tc.fails || strings.Contains(err.Error(), "dial") {
					t.Fatalf("wrong rejection: %v", err)
				}
				return
			}
			if err != nil || len(nodes) != 8 {
				t.Fatalf("pinned omission rejected: %v", err)
			}
			for _, n := range nodes {
				if n.Kind == "recommendation" && n.Body != cisAWSComputeBody(tc.omitted[n.Citation]...) {
					t.Errorf("wrong fields in %s", n.Citation)
				}
			}
		})
	}
}

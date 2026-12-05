package knowledge

import (
	"strings"
	"testing"
)

func validDated(id string) string {
	return "- id: " + id + "\n" +
		"  kind: provision_validity\n" +
		"  target: {key: 'vn:vbpl:1', anchor: dieu-5}\n" +
		"  claim: {status_class: in_force, eff_from: '2099-01-01'}\n" +
		"  evidence:\n" +
		"    - key: 'vn:vbpl:2'\n      anchor: dieu-1\n      fields: [status_class, eff_from]\n      quote: 'effective 01/01/2099'\n      dates: {eff_from: '01/01/2099'}\n" +
		"  depends:\n    contract: 999\n    target:" + validProvision("      ") +
		"    evidence:\n      -" + validProvision("        ") +
		"  reviewed: {date: '2099-01-01', by: owner, method: human}\n"
}

func TestDated_DuplicateTargets(t *testing.T) {
	_, err := ParseWithRules("vn", []byte(validDated("dated-a")+validDated("dated-b")), RulesVersion2)
	if err == nil || !strings.Contains(err.Error(), "duplicate target") {
		t.Fatalf("duplicate stale targets: %v", err)
	}
}

func TestDated_VersionsAndStructure(t *testing.T) {
	data := validDated("dated-a")
	file, err := ParseWithRules("vn", []byte(data), RulesVersion2)
	if err != nil || file.Len() != 1 || len(file.ValidityClaims) != 1 || file.ValidityClaims[0].Contract != 999 {
		t.Fatalf("file=%+v err=%v", file, err)
	}
	if _, err = Parse("vn", []byte(data)); err == nil || !strings.Contains(err.Error(), "unknown kind") {
		t.Fatalf("legacy: %v", err)
	}
	if _, err = ParseWithRules("vn", nil, "knowledge/3"); err == nil {
		t.Fatal("unknown version accepted")
	}
	if _, err = ParseWithRules("vn", []byte(validEffect("effect-a")), RulesVersion2); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(string) string{
		"missing date":       replaced(", eff_from: '2099-01-01'", ""),
		"null date":          replaced("eff_from: '2099-01-01'", "eff_from: null"),
		"bad interval":       replaced("eff_from: '2099-01-01'", "eff_from: '2099-01-01', eff_to: '2098-01-01'"),
		"missing coverage":   replaced("fields: [status_class, eff_from]", "fields: [status_class]"),
		"duplicate field":    replaced("fields: [status_class, eff_from]", "fields: [status_class, status_class, eff_from]"),
		"unknown field":      replaced("fields: [status_class, eff_from]", "fields: [status_class, unexpected]"),
		"missing date token": replaced("dates: {eff_from: '01/01/2099'}", "dates: {}"),
		"extra date token":   replaced("dates: {eff_from: '01/01/2099'}", "dates: {eff_from: '01/01/2099', eff_to: x}"),
		"missing dependency": replaced("    evidence:\n      -"+validProvision("        "), "    evidence: []\n"),
		"zero contract":      replaced("contract: 999", "contract: 0"),
		"bad status":         replaced("status_class: in_force", "status_class: other"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseWithRules("vn", []byte(edit(data)), RulesVersion2); err == nil {
				t.Fatal("accepted invalid input")
			}
		})
	}
}

func TestDated_GlobalID(t *testing.T) {
	_, err := ParseWithRules("vn", []byte(validDated("same-id")+validEffect("same-id")), RulesVersion2)
	if err == nil || !strings.Contains(err.Error(), "duplicate id") {
		t.Fatalf("err=%v", err)
	}
}

func TestDated_EvidenceNormalizedWithDependencies(t *testing.T) {
	data := validDated("dated-a")
	data = strings.Replace(data, "fields: [status_class, eff_from]", "fields: [eff_from]", 1)
	source := "    - key: 'vn:vbpl:3'\n      anchor: dieu-2\n      fields: [status_class]\n      quote: 'another source quote'\n      dates: {}\n"
	data = strings.Replace(data, "  depends:\n", source+"  depends:\n", 1)
	dep := strings.Replace(validProvision("        "), "14/2020/nd-cp", "different-number", 1)
	data = strings.Replace(data, "  reviewed:", "      -"+dep+"  reviewed:", 1)
	file, err := ParseWithRules("vn", []byte(data), RulesVersion2)
	if err != nil {
		t.Fatal(err)
	}
	evidence := file.ValidityClaims[0].Evidence
	if len(evidence) != 2 || evidence[0].Key != "vn:vbpl:3" || evidence[0].Depends.NumberNorm != "different-number" || evidence[1].Key != "vn:vbpl:2" || evidence[1].Depends.NumberNorm != "14/2020/nd-cp" {
		t.Fatalf("evidence=%+v", evidence)
	}
}

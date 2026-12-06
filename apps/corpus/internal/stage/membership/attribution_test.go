package membership

import (
	"reflect"
	"testing"
)

func TestAttributeEvidence_CurrentKinds(t *testing.T) {
	for _, tc := range []struct{ kind, value, stage, item string }{
		{"agency", "62", "discover", "vbpl:central"},
		{"term", "law", "discover", "vbpl:central"},
		{"pinned", "vn:vbpl:1", "discover", "vbpl:central"},
		{"named", "71/2025/QH15", "discover", "vbpl:named:71/2025/QH15"},
		{"secondary_probe", "chinhphu:keyword:a|b|1", "discover", "chinhphu:keyword:a|b"},
		{"secondary_probe", "chinhphu:named:367/QĐ-TTg@2026-02-28|218029", "discover", "chinhphu:named:367/QĐ-TTg@2026-02-28"},
		{"relation", "vn:vbpl:1|A|B", "expand", "vn:vbpl:1"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			record := EvidenceRecord{DocumentKey: "vn:vbpl:2", Stage: tc.stage, ItemKey: tc.item, State: "current", Support: SupportTuple{RuleKind: tc.kind, RuleValue: tc.value, Evidence: EvidenceRef{ResponseSHA256: "response", ArtifactHash: "hash", Path: "path"}}}
			got, err := AttributeEvidence(record)
			if err != nil || !reflect.DeepEqual(got, record) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
			record.Stage = "wrong"
			if _, err = AttributeEvidence(record); err == nil {
				t.Fatal("accepted wrong current stage")
			}
			record.Stage = tc.stage
			record.ItemKey = "wrong"
			if _, err = AttributeEvidence(record); err == nil {
				t.Fatal("accepted wrong current owner")
			}
			for _, state := range []string{"retained", "removed"} {
				record.State = state
				got, err = AttributeEvidence(record)
				if err != nil || got.Stage != "discover" || got.ItemKey != "vbpl:central" || got.DocumentKey != record.DocumentKey || got.State != state || !reflect.DeepEqual(got.Support, record.Support) {
					t.Fatalf("got=%+v err=%v", got, err)
				}
				again, err := AttributeEvidence(got)
				if err != nil || !reflect.DeepEqual(again, got) {
					t.Fatalf("again=%+v err=%v", again, err)
				}
			}
		})
	}
}

func TestAttributeEvidence_RejectsInvalidValuesInEveryState(t *testing.T) {
	for _, tc := range []struct{ kind, value string }{
		{"unknown", "x"}, {"agency", ""},
		{"secondary_probe", "chinhphu:keyword:a"}, {"secondary_probe", "chinhphu:keyword:|1"}, {"secondary_probe", "chinhphu:keyword:a|01"}, {"secondary_probe", "bad:a|1"}, {"secondary_probe", "chinhphu:named:bad|1"},
		{"relation", "vn:vbpl:1"}, {"relation", ":vbpl:1|A"}, {"relation", "vn:vbpl:|A"}, {"relation", "vn:vbpl:1|"}, {"relation", "vn:other:vbpl:1|A"},
	} {
		for _, state := range []string{"current", "retained", "removed"} {
			record := EvidenceRecord{Stage: "discover", ItemKey: "vbpl:central", State: state, Support: SupportTuple{RuleKind: tc.kind, RuleValue: tc.value}}
			if _, err := AttributeEvidence(record); err == nil {
				t.Errorf("accepted %s/%s in %s", tc.kind, tc.value, state)
			}
		}
	}
	record := EvidenceRecord{State: "unknown", Support: SupportTuple{RuleKind: "term", RuleValue: "law"}}
	if _, err := AttributeEvidence(record); err == nil {
		t.Fatal("accepted unknown state")
	}
}

func TestParseSupportValue_SeparatesKeyAndEvidenceValue(t *testing.T) {
	for _, tc := range []struct{ kind, value, key, part string }{
		{"secondary_probe", "chinhphu:keyword:a|b|5", "chinhphu:keyword:a|b", "5"},
		{"secondary_probe", "chinhphu:named:367/QĐ-TTg@2026-02-28|5", "chinhphu:named:367/QĐ-TTg@2026-02-28", "5"},
		{"relation", "vn:vbpl:1|A|B", "vn:vbpl:1", "A|B"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			key, part, err := ParseSupportValue(SupportTuple{RuleKind: tc.kind, RuleValue: tc.value})
			if err != nil || key != tc.key || part != tc.part {
				t.Fatalf("key=%q part=%q err=%v", key, part, err)
			}
		})
	}
}

package releasechange

import (
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestSubject_ValidatesStageItem(t *testing.T) {
	if err := (Subject{Type: detector.SubjectStageItem, Fields: []string{"build", "vn/20990101"}}).Validate(); err != nil {
		t.Fatalf("stage item subject rejected: %v", err)
	}
	if err := (Subject{Type: detector.SubjectStageItem, Fields: []string{"build"}}).Validate(); err == nil {
		t.Fatal("incomplete stage item subject accepted")
	}
}

func TestDecodeFindings_PreservesSchema2Exactness(t *testing.T) {
	for _, field := range []string{`"gap_policy":{}`, `"stage_gaps":[]`, `"GAP_POLICY":null`, `"STAGE_GAPS":[]`} {
		data := fmt.Sprintf(`{"schema":2,"bindings":{},"detectors":{},"findings":[],"new":[],"gone":[],"carried":[],"unmatched":[],%s}`, field)
		if _, err := DecodeFindings([]byte(data)); err == nil {
			t.Errorf("schema 2 accepted %s", field)
		}
	}
	if _, err := DecodeFindings([]byte(`{"schema":2,"bindings":{},"detectors":{},"findings":[],"new":[],"gone":[],"carried":[],"unmatched":[]}`)); err != nil {
		t.Fatalf("historical schema 2 rejected: %v", err)
	}
}

func TestValidateStageGaps_AllowsEmptyDetailForExistingKinds(t *testing.T) {
	rows := []StageGap{
		{Stage: "chunk", ItemKey: "vn/20990101", Kind: "no_chunks"},
		{Stage: "extract", ItemKey: "vn/20990101", Kind: "no_tree"},
		{Stage: "extract", ItemKey: "vn/20990101", Kind: "ocr_flagged"},
		{Stage: "extract", ItemKey: "vn/20990101", Kind: "tree_too_large"},
	}
	if err := validateStageGaps(rows, stage.GapPolicy{}); err != nil {
		t.Fatalf("existing gap kinds with empty detail rejected: %v", err)
	}
}

func TestDecodeFindings_Schema3PolicyAndStageGaps(t *testing.T) {
	data := fmt.Sprintf(`{"schema":3,"bindings":{},"detectors":{},"findings":[],"new":[],"gone":[],"carried":[],"unmatched":[],"gap_policy":{"registry_sha256":%q,"migrations":[{"name":"knowledge-stale/1","kind":"knowledge_stale","mode":"observe"}]},"stage_gaps":[{"stage":"build","item_key":"vn/20990101","kind":"knowledge_stale","detail":"entry:stale","finding_key":"finding-1"}]}`, detector.MigrationRegistryHash())
	file, err := DecodeFindings([]byte(data))
	if err != nil {
		t.Fatalf("schema 3 rejected: %v", err)
	}
	if file.Schema != 3 || file.GapPolicy == nil || len(file.StageGaps) != 1 || file.StageGaps[0].FindingKey == nil || *file.StageGaps[0].FindingKey != "finding-1" {
		t.Fatalf("decoded schema 3 = %+v", file)
	}
}

func TestDecodeFindings_RejectsInvalidSchema3PolicyOrRows(t *testing.T) {
	base := fmt.Sprintf(`{"schema":3,"bindings":{},"detectors":{},"findings":[],"new":[],"gone":[],"carried":[],"unmatched":[],"gap_policy":{"registry_sha256":%q,"migrations":[{"name":"knowledge-stale/1","kind":"knowledge_stale","mode":"observe"}]},"stage_gaps":[]}`, detector.MigrationRegistryHash())
	for _, data := range []string{
		strings.Replace(base, `"registry_sha256":"`+detector.MigrationRegistryHash()+`"`, `"registry_sha256":"bad"`, 1),
		strings.Replace(base, `"stage_gaps":[]`, `"stage_gaps":[{"stage":"build","item_key":"k","kind":"knowledge_stale","detail":"d","finding_key":"f"},{"stage":"build","item_key":"k","kind":"knowledge_stale","detail":"d","finding_key":"f"}]`, 1),
		strings.Replace(base, `"stage_gaps":[]`, `"stage_gaps":[{"stage":"build","item_key":"k","kind":"knowledge_stale","finding_key":null}]`, 1),
		strings.Replace(base, `"gap_policy":{"registry_sha256":"`+detector.MigrationRegistryHash()+`","migrations":[{"name":"knowledge-stale/1","kind":"knowledge_stale","mode":"observe"}]}`, `"gap_policy":{}`, 1),
	} {
		if _, err := DecodeFindings([]byte(data)); err == nil {
			t.Errorf("invalid schema 3 accepted: %s", data)
		}
	}
}
